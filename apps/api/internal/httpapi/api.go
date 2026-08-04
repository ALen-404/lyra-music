// Package httpapi exposes Lyra's REST surface. It is deliberately small: the
// browser talks to it directly (no Next.js proxy hop), which keeps SSE simple.
package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"path"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/google/uuid"

	"github.com/ALen-404/lyra-music/apps/api/internal/build"
	"github.com/ALen-404/lyra-music/apps/api/internal/events"
	"github.com/ALen-404/lyra-music/apps/api/internal/presets"
	"github.com/ALen-404/lyra-music/apps/api/internal/provider"
	"github.com/ALen-404/lyra-music/apps/api/internal/storage"
	"github.com/ALen-404/lyra-music/apps/api/internal/store"
)

// maxDurationSec caps what any request may ask for, independent of model
// limits. A self-host operator can raise it; the point is that an unbounded
// duration is somebody else's API bill.
const maxDurationSec = 300

// maxTakes caps one batch. ACE-Step's own batch ceiling is 8, and on a metered
// provider each take is a separate bill, so an unbounded count is somebody
// else's money.
const maxTakes = 8

// maxAvoidBytes caps the negative prompt. The body is already limited to a
// megabyte; this is about the field being a phrase rather than a document,
// since it is a list of things to steer away from and not lyrics.
const maxAvoidBytes = 2000

type API struct {
	Store    *store.Store
	Storage  storage.Backend
	Registry *provider.Registry
	Hub      *events.Hub
	Log      *slog.Logger
	Origins  []string
	// Presets are starting points loaded from disk at boot.
	Presets []presets.Preset
	// Styles are the clickable prompt vocabulary, also from disk.
	Styles []presets.StyleGroup
	// AccessPassword, when non-empty, gates every route behind a shared secret.
	AccessPassword string
}

func (a *API) Router() http.Handler {
	r := chi.NewRouter()
	r.Use(middleware.RequestID, middleware.Recoverer, a.cors, a.requireAccess)

	r.Route("/api", func(r chi.Router) {
		r.Get("/health", a.health)
		r.Get("/session", a.session)
		r.Post("/session", a.session)
		r.Get("/providers", a.listProviders)
		r.Get("/providers/{name}/check", a.checkProvider)
		r.Get("/usage", a.usage)
		r.Get("/presets", a.listPresets)
		r.Get("/styles", a.listStyles)
		r.Get("/library", a.library)
		r.Post("/export", a.export)

		r.Route("/generations", func(r chi.Router) {
			r.Post("/", a.createGeneration)
			r.Get("/", a.listGenerations)
			r.Get("/{id}", a.getGeneration)
			r.Get("/{id}/events", a.streamGeneration)
			r.Get("/{id}/audio", a.getAudio)
			r.Post("/{id}/favourite", a.setFavourite)
			r.Post("/{id}/name", a.setName)
			r.Post("/cancel", a.cancelGenerations)
			r.Post("/import", a.importAudio)
			r.Post("/delete", a.deleteGenerations)
		})
	})

	return r
}

// health is the one endpoint that is unauthenticated and that everything
// already calls, so it is where "what is running, and is the queue moving?"
// belongs. A container that is up while the queue has not drained in an hour is
// the failure mode an operator cannot otherwise see: nothing restarts, nothing
// logs, and takes simply stop finishing.
func (a *API) health(w http.ResponseWriter, r *http.Request) {
	if err := a.Store.Pool.Ping(r.Context()); err != nil {
		writeErr(w, http.StatusServiceUnavailable, "database unreachable")
		return
	}

	body := map[string]any{"status": "ok", "version": build.String()}
	if q, err := a.Store.QueueDepth(r.Context()); err == nil {
		body["queued"] = q.Queued
		body["running"] = q.Running
		if q.OldestQueuedSec != nil {
			body["oldestQueuedSec"] = int(*q.OldestQueuedSec)
		}
	}
	writeJSON(w, http.StatusOK, body)
}

func (a *API) listProviders(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, a.Registry.Catalog())
}

// checkProvider asks a provider whether its credentials actually work, rather
// than letting the user discover it through a failed generation a minute later.
func (a *API) checkProvider(w http.ResponseWriter, r *http.Request) {
	name := chi.URLParam(r, "name")
	p, err := a.Registry.Get(name)
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{
			"provider": name, "ok": false,
			"error": err.Error(), "hint": provider.Hint(err),
		})
		return
	}

	v, ok := p.(provider.Validator)
	if !ok {
		// Nothing to check is not the same as a failed check.
		writeJSON(w, http.StatusOK, map[string]any{
			"provider": name, "ok": true, "checked": false,
		})
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()

	if err := v.Validate(ctx); err != nil {
		writeJSON(w, http.StatusOK, map[string]any{
			"provider": name, "ok": false, "checked": true,
			"error": err.Error(), "hint": provider.Hint(err),
		})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"provider": name, "ok": true, "checked": true,
	})
}

// withHint fills the derived error hint before a generation goes out over the
// wire. Derived rather than stored so improving the mapping improves old rows.
func withHint(g *store.Generation) *store.Generation {
	if g != nil && g.Error != nil && *g.Error != "" {
		g.ErrorHint = provider.HintForMessage(*g.Error)
	}
	return g
}

type createGenerationBody struct {
	Prompt      string     `json:"prompt"`
	Lyrics      string     `json:"lyrics"`
	Provider    string     `json:"provider"`
	Model       string     `json:"model"`
	DurationSec float64    `json:"durationSec"`
	ProjectID   *uuid.UUID `json:"projectId"`

	// Seed re-runs a stored recipe. Omit it and Lyra mints one — every take
	// gets a seed either way, because a take without one cannot be re-rolled.
	Seed *int64 `json:"seed"`
	// ParentID records which take this was rolled from.
	ParentID *uuid.UUID `json:"parentId"`
	// Params are provider-specific knobs, passed through to the provider's
	// input mapper untouched. Keys Lyra owns (durationSec, seed) are ignored
	// here; use the dedicated fields.
	Params map[string]any `json:"params"`
	// Count queues several takes of the same recipe, sharing a batch and
	// differing only by seed. Defaults to 1.
	Count int `json:"count"`

	// Task defaults to "generate". Anything else acts on SourceID's audio and
	// is rejected unless the chosen model advertises it.
	Task provider.Task `json:"task"`
	// SourceID is the take whose audio the task works on.
	SourceID      *uuid.UUID `json:"sourceId"`
	RangeStartSec *float64   `json:"rangeStartSec"`
	RangeEndSec   *float64   `json:"rangeEndSec"`

	// Strength is how far from the source audio the result may travel, 0 to 1.
	// A pointer because omitting it and asking for 0 are different requests:
	// omitted leaves the model's default alone, 0 asks it to stay as close as
	// it can. Refused unless the model advertises the knob.
	Strength *float64 `json:"strength"`
	// Avoid is what the result should not contain.
	Avoid string `json:"avoid"`
	// Instrumental asks for no singing. The provider decides how to say that
	// to its model; callers do not put marker text in `lyrics` themselves.
	Instrumental bool `json:"instrumental"`
	// VocalLanguage is a short code — "en", "ja", "yue". Empty leaves it to
	// the model, and it is refused rather than ignored when unrecognised.
	VocalLanguage string `json:"vocalLanguage"`
}

// reservedParams are the input keys Lyra decides. They arrive as dedicated
// request fields, get validated, and are then written by the provider's input
// mapper.
//
// Extra is applied last so power users can reach model-specific knobs without
// waiting for a mapper update — which also meant a caller could set them here
// and win. `{"durationSec":15,"params":{"duration":100000}}` passed the 300s
// cap and the model's own MaxSec and then asked for twenty-eight hours of
// audio, billed by the second to the operator's account; `params:{"task":...}`
// reached a verb the operator never enabled, and `params:{"model":...}` a model
// that is not in the catalogue.
//
// Refused at the boundary rather than filtered in the worker, because a caller
// who set one of these meant something by it and should be told it did not
// happen.
// Keys are lowercase and lookups are lowercased: JSON is case-sensitive but the
// providers' input objects are not a namespace anyone should have to guess the
// casing of, and "Duration" getting through would defeat the point.
//
// durationSec is deliberately absent. Lyra writes it into the blob itself, so
// every take's stored params carry it — and "roll again" and the audio verbs
// hand those params straight back. Refusing it would fail a normal round trip.
// It is also harmless: CreateGeneration overwrites it from the request's own
// field, and the worker strips it before anything reaches a provider.
var reservedParams = map[string]bool{
	"duration": true, "seed": true,
	"model": true, "task": true, "prompt": true, "lyrics": true,
	"repaint_start": true, "repaint_end": true,
	"vocal_language": true, "instrumental": true,
	"repainting_start": true, "repainting_end": true,
	"repaint_strength": true, "repaint_mode": true,
	"audio_cover_strength": true, "lm_negative_prompt": true,
	"output_format": true, "audio_format": true,
}

func reservedParam(params map[string]any) string {
	for k := range params {
		if reservedParams[strings.ToLower(k)] {
			return k
		}
	}
	return ""
}

func (a *API) createGeneration(w http.ResponseWriter, r *http.Request) {
	var body createGenerationBody
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON body")
		return
	}

	if body.Prompt == "" {
		writeErr(w, http.StatusBadRequest, "prompt is required")
		return
	}
	if bad := reservedParam(body.Params); bad != "" {
		writeErr(w, http.StatusBadRequest, fmt.Sprintf(
			"params may not contain %q: it is set from the request's own fields, "+
				"and overriding it here would bypass the limits this endpoint applies",
			bad))
		return
	}
	if body.DurationSec <= 0 {
		body.DurationSec = 15
	}
	if body.DurationSec > maxDurationSec {
		body.DurationSec = maxDurationSec
	}

	// Resolve provider and model up front, so a typo fails at request time with
	// a useful message instead of surfacing as a failed job a minute later.
	p, err := a.Registry.Get(body.Provider)
	if err != nil {
		status := http.StatusBadRequest
		if errors.Is(err, provider.ErrNotConfigured) {
			status = http.StatusPreconditionFailed
		}
		writeErr(w, status, err.Error())
		return
	}
	model, found := findModel(p.Models(), body.Model)
	if !found {
		writeErr(w, http.StatusBadRequest,
			"provider "+body.Provider+" has no model "+body.Model)
		return
	}

	if !body.Task.Valid() {
		writeErr(w, http.StatusBadRequest, "unknown task "+string(body.Task))
		return
	}
	if !model.Supports(body.Task) {
		writeErr(w, http.StatusBadRequest, fmt.Sprintf(
			"%s cannot %s. Pick a model that can, or generate from scratch.",
			model.Label, body.Task))
		return
	}
	if body.Task.ActsOnAudio() {
		if err := a.checkSource(r, body); err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
	}

	if body.Seed != nil && *body.Seed < 0 {
		writeErr(w, http.StatusBadRequest, "seed must not be negative")
		return
	}
	/*
	 * A knob is refused rather than dropped when the model does not read it.
	 *
	 * Silently ignoring it is the failure mode this codebase keeps finding in
	 * other people's clients and in its own past: the caller said something,
	 * the record says they said it, and nothing about the audio was different.
	 * Better to be told now.
	 */
	if body.Strength != nil {
		if *body.Strength < 0 || *body.Strength > 1 {
			writeErr(w, http.StatusBadRequest, "strength must be between 0 and 1")
			return
		}
		if !model.Honours(provider.KnobStrength) {
			writeErr(w, http.StatusBadRequest, model.Label+" has no dial for how far from the source to go.")
			return
		}
		if !body.Task.ActsOnAudio() {
			writeErr(w, http.StatusBadRequest,
				"strength says how far from the source to go, and generating from scratch has no source.")
			return
		}
		if body.Task == provider.TaskExtend {
			writeErr(w, http.StatusBadRequest,
				"strength does not apply to extending: a continuation has no span to hold on to.")
			return
		}
	}
	/*
	 * A language the model was not trained on is refused, not forwarded.
	 *
	 * Upstream does no validation: the value is tokenised into the metadata
	 * header verbatim, so "english" instead of "en" does not fail — it poisons
	 * the header and the take comes back sung in whatever the model guessed.
	 * Silently accepting it would be a control that does nothing, which is the
	 * one thing this endpoint refuses to ship.
	 */
	body.VocalLanguage = strings.ToLower(strings.TrimSpace(body.VocalLanguage))
	if !provider.ValidVocalLanguage(body.VocalLanguage) {
		writeErr(w, http.StatusBadRequest,
			fmt.Sprintf("%q is not a language this model sings in — use a short code like \"en\", \"ja\" or \"yue\".",
				body.VocalLanguage))
		return
	}
	body.Avoid = strings.TrimSpace(body.Avoid)
	if body.Avoid != "" {
		if len(body.Avoid) > maxAvoidBytes {
			writeErr(w, http.StatusBadRequest,
				fmt.Sprintf("avoid must be %d characters or fewer", maxAvoidBytes))
			return
		}
		if !model.Honours(provider.KnobAvoid) {
			writeErr(w, http.StatusBadRequest, model.Label+" does not take a list of things to avoid.")
			return
		}
	}
	if body.Count <= 0 {
		body.Count = 1
	}
	if body.Count > maxTakes {
		writeErr(w, http.StatusBadRequest,
			fmt.Sprintf("count must be %d or fewer", maxTakes))
		return
	}

	// Price is recorded per take at queue time, so history stays accurate when
	// a catalogue price later changes.
	var cost *float64
	for _, m := range p.Models() {
		if m.ID == body.Model {
			cost = m.CostPerRunUSD
			break
		}
	}

	takes, err := a.Store.CreateBatch(r.Context(), store.NewGeneration{
		ProjectID:       body.ProjectID,
		Prompt:          body.Prompt,
		Lyrics:          body.Lyrics,
		Provider:        body.Provider,
		Model:           body.Model,
		DurationSec:     body.DurationSec,
		Params:          body.Params,
		Seed:            body.Seed,
		ParentID:        body.ParentID,
		CostEstimateUSD: cost,
		Task:            string(body.Task),
		SourceID:        body.SourceID,
		RangeStartSec:   body.RangeStartSec,
		RangeEndSec:     body.RangeEndSec,
		Strength:        body.Strength,
		Avoid:           body.Avoid,
		Instrumental:    body.Instrumental,
		VocalLanguage:   body.VocalLanguage,
	}, body.Count)
	if err != nil {
		a.Log.Error("create generation", "err", err)
		writeErr(w, http.StatusInternalServerError, "could not queue generation")
		return
	}

	// Always an array, even for one take: a caller that handles a batch handles
	// a single take for free, and the reverse is where clients grow special cases.
	writeJSON(w, http.StatusAccepted, takes)
}

func (a *API) listPresets(w http.ResponseWriter, r *http.Request) {
	// Never null: the client should be able to map over this without a guard.
	if a.Presets == nil {
		writeJSON(w, http.StatusOK, []presets.Preset{})
		return
	}
	writeJSON(w, http.StatusOK, a.Presets)
}

func (a *API) listStyles(w http.ResponseWriter, r *http.Request) {
	if a.Styles == nil {
		writeJSON(w, http.StatusOK, []presets.StyleGroup{})
		return
	}
	writeJSON(w, http.StatusOK, a.Styles)
}

// usage reports spend so far this month against the operator's own provider
// key. Lyra cannot enforce a cap — Replicate exposes no quota or spend
// endpoint — so the least it can do is show the number.
func (a *API) usage(w http.ResponseWriter, r *http.Request) {
	u, err := a.Store.MonthToDateUsage(r.Context())
	if err != nil {
		a.Log.Error("usage", "err", err)
		writeErr(w, http.StatusInternalServerError, "could not total usage")
		return
	}
	writeJSON(w, http.StatusOK, u)
}

func (a *API) listGenerations(w http.ResponseWriter, r *http.Request) {
	// One run, by the id its URL uses. Paging does not apply: a batch is at
	// most eight takes and they are only meaningful together.
	if raw := r.URL.Query().Get("batchId"); raw != "" {
		id, err := uuid.Parse(raw)
		if err != nil {
			writeErr(w, http.StatusBadRequest, "batchId must be a uuid")
			return
		}
		gs, err := a.Store.ListBatch(r.Context(), id)
		if err != nil {
			a.Log.Error("list batch", "err", err)
			writeErr(w, http.StatusInternalServerError, "could not list generations")
			return
		}
		for _, g := range gs {
			withHint(g)
		}
		writeJSON(w, http.StatusOK, gs)
		return
	}

	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))

	// The cursor is the previous page's oldest take: its timestamp and its id,
	// because a batch inserted in one transaction shares a timestamp and an
	// ordering on time alone would drop or repeat takes at the boundary.
	var before *time.Time
	var beforeID *uuid.UUID
	if raw := r.URL.Query().Get("before"); raw != "" {
		t, err := time.Parse(time.RFC3339Nano, raw)
		if err != nil {
			writeErr(w, http.StatusBadRequest, "before must be an RFC 3339 timestamp")
			return
		}
		before = &t

		id, err := uuid.Parse(r.URL.Query().Get("beforeId"))
		if err != nil {
			writeErr(w, http.StatusBadRequest, "before requires beforeId, the id of the take it names")
			return
		}
		beforeID = &id
	}

	gs, err := a.Store.ListGenerations(r.Context(), limit, before, beforeID)
	if err != nil {
		a.Log.Error("list generations", "err", err)
		writeErr(w, http.StatusInternalServerError, "could not list generations")
		return
	}
	for _, g := range gs {
		withHint(g)
	}
	writeJSON(w, http.StatusOK, gs)
}

func (a *API) getGeneration(w http.ResponseWriter, r *http.Request) {
	g, ok := a.load(w, r)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, withHint(g))
}

// getAudio streams the finished audio. Addressing by generation ID rather than
// object key means a client can never reach an arbitrary path in the bucket.
func (a *API) getAudio(w http.ResponseWriter, r *http.Request) {
	g, ok := a.load(w, r)
	if !ok {
		return
	}
	if g.AudioKey == nil {
		writeErr(w, http.StatusNotFound, "generation has no audio yet")
		return
	}

	obj, err := a.Storage.Open(r.Context(), *g.AudioKey)
	if err != nil {
		a.Log.Error("open audio", "id", g.ID, "key", *g.AudioKey, "err", err)
		if errors.Is(err, storage.ErrNotFound) {
			writeErr(w, http.StatusNotFound, "audio object is missing from storage")
			return
		}
		writeErr(w, http.StatusInternalServerError, "could not read audio")
		return
	}
	defer obj.Body.Close()

	ct := obj.ContentType
	if ct == "" {
		ct = "application/octet-stream"
	}
	w.Header().Set("Content-Type", ct)

	// Immutable: the object key contains the generation ID and is never reused.
	//
	// `private` once a password is set, because `public` is an instruction that
	// a shared cache may store the response and hand it to anyone — and a proxy
	// with caching in front of a password-protected Lyra would then serve audio
	// to a request carrying no cookie at all.
	cache := "public"
	if a.AccessPassword != "" {
		cache = "private"
	}
	w.Header().Set("Cache-Control", cache+", max-age=31536000, immutable")

	/*
	 * Range requests, which this route used to refuse outright with
	 * `Accept-Ranges: none`.
	 *
	 * That refusal means a browser cannot seek into a file it has not finished
	 * downloading — so switching between a run's takes at the same playhead
	 * landed at 0:00 every time, and scrubbing a long take did nothing until it
	 * had arrived in full. Both storage backends already hand back a seeker:
	 * the filesystem an *os.File, S3 a minio object. ServeContent does the rest,
	 * including conditional requests, which is free given the key is immutable.
	 */
	if seeker, ok := obj.Body.(io.ReadSeeker); ok {
		http.ServeContent(w, r, path.Base(*g.AudioKey), g.CreatedAt, seeker)
		return
	}

	// A backend that cannot seek still streams, it just cannot be scrubbed.
	w.Header().Set("Content-Length", strconv.FormatInt(obj.Size, 10))
	w.Header().Set("Accept-Ranges", "none")
	if _, err := io.Copy(w, obj.Body); err != nil {
		a.Log.Warn("audio stream interrupted", "id", g.ID, "err", err)
	}
}

// load resolves the {id} path param to a generation, writing the error response
// itself and reporting whether the caller should continue.
func (a *API) load(w http.ResponseWriter, r *http.Request) (*store.Generation, bool) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid generation id")
		return nil, false
	}
	g, err := a.Store.GetGeneration(r.Context(), id)
	if errors.Is(err, store.ErrNotFound) {
		writeErr(w, http.StatusNotFound, "generation not found")
		return nil, false
	}
	if err != nil {
		a.Log.Error("get generation", "id", id, "err", err)
		writeErr(w, http.StatusInternalServerError, "could not load generation")
		return nil, false
	}
	return g, true
}

func (a *API) cors(next http.Handler) http.Handler {
	allowed := make(map[string]bool, len(a.Origins))
	for _, o := range a.Origins {
		allowed[o] = true
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if origin := r.Header.Get("Origin"); origin != "" && (allowed[origin] || allowed["*"]) {
			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Set("Vary", "Origin")
			w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
			w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization")
			// The frontend is a different origin from the API, so the session
			// cookie only travels if credentials are explicitly allowed. This is
			// safe because the origin list is an allowlist, never "*".
			w.Header().Set("Access-Control-Allow-Credentials", "true")
		}
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// checkSource refuses a task whose source is absent, unfinished, or whose range
// is nonsense — all of which are cheaper to catch here than after a paid run.
func (a *API) checkSource(r *http.Request, body createGenerationBody) error {
	if body.SourceID == nil {
		return fmt.Errorf("%s needs a sourceId", body.Task)
	}
	src, err := a.Store.GetGeneration(r.Context(), *body.SourceID)
	if errors.Is(err, store.ErrNotFound) {
		return fmt.Errorf("no take with id %s", *body.SourceID)
	}
	if err != nil {
		return fmt.Errorf("could not load the source take")
	}
	if src.Status != store.StatusSucceeded || src.AudioKey == nil {
		return fmt.Errorf("that take has no audio to work from")
	}

	if body.Task == provider.TaskRepaint {
		if body.RangeStartSec == nil || body.RangeEndSec == nil {
			return fmt.Errorf("repaint needs rangeStartSec and rangeEndSec")
		}
		if *body.RangeEndSec <= *body.RangeStartSec {
			return fmt.Errorf("the range must end after it starts")
		}
		if *body.RangeStartSec < 0 {
			return fmt.Errorf("the range cannot start before zero")
		}
		if src.DurationSec != nil && *body.RangeStartSec >= *src.DurationSec {
			return fmt.Errorf("the range starts past the end of that take")
		}
	}

	/*
	 * An extend has to actually be longer.
	 *
	 * durationSec means the total length you want out, so for an extend it must
	 * exceed what the source already is — asking for thirty seconds of a
	 * forty-five second take is not a continuation, it is a request the model
	 * has no way to honour. This could not be checked before because "extend"
	 * was mapped onto a task type that ignored the length entirely; now that it
	 * is a repaint of the span past the end, the number is load-bearing and a
	 * bad one produces a window that ends before it starts.
	 */
	if body.Task == provider.TaskExtend && src.DurationSec != nil {
		if body.DurationSec <= *src.DurationSec {
			return fmt.Errorf(
				"that take is already %.0fs — ask for a total longer than that to continue it",
				*src.DurationSec)
		}
	}
	return nil
}

func findModel(models []provider.Model, id string) (provider.Model, bool) {
	for _, m := range models {
		if m.ID == id {
			return m, true
		}
	}
	return provider.Model{}, false
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}
