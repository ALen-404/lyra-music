package httpapi

import (
	"archive/zip"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/ALen-404/lyra-music/apps/api/internal/store"
)

// maxExport bounds one archive. Export streams, so memory is not the concern —
// this is about not silently starting a job that runs for an hour.
const maxExport = 200

func (a *API) setFavourite(w http.ResponseWriter, r *http.Request) {
	g, ok := a.load(w, r)
	if !ok {
		return
	}

	var body struct {
		Favourite bool `json:"favourite"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 4<<10)).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON body")
		return
	}

	if err := a.Store.SetFavourite(r.Context(), g.ID, body.Favourite); err != nil {
		a.Log.Error("set favourite", "id", g.ID, "err", err)
		writeErr(w, http.StatusInternalServerError, "could not update the take")
		return
	}
	g.Favourite = body.Favourite
	writeJSON(w, http.StatusOK, g)
}

type deleteBody struct {
	IDs []uuid.UUID `json:"ids"`
	// UnfavouritedOnly prunes everything unstarred. The only bulk delete
	// offered, because it is the one nobody regrets.
	UnfavouritedOnly bool `json:"unfavouritedOnly"`
}

// deleteGenerations removes takes and the audio they pointed at. Rows go first:
// a row without its audio is a broken take, whereas an orphaned object is
// merely wasted space, and the second is the better failure to have.
func (a *API) deleteGenerations(w http.ResponseWriter, r *http.Request) {
	var body deleteBody
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	if len(body.IDs) == 0 && !body.UnfavouritedOnly {
		writeErr(w, http.StatusBadRequest, "name some ids, or set unfavouritedOnly")
		return
	}

	deleted, err := a.Store.Delete(r.Context(), store.DeleteRequest{
		IDs:              body.IDs,
		UnfavouritedOnly: body.UnfavouritedOnly,
	})
	if err != nil {
		a.Log.Error("delete generations", "err", err)
		writeErr(w, http.StatusInternalServerError, "could not delete")
		return
	}

	var orphaned int
	for _, key := range deleted.Keys {
		if err := a.Storage.Delete(r.Context(), key); err != nil {
			// The row is already gone, so this is wasted space rather than a
			// failed request. Log it and keep going.
			a.Log.Warn("audio left behind after delete", "key", key, "err", err)
			orphaned++
		}
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"deleted":  len(deleted.IDs),
		"orphaned": orphaned,
	})
}

func (a *API) library(w http.ResponseWriter, r *http.Request) {
	counts, err := a.Store.LibraryCounts(r.Context())
	if err != nil {
		a.Log.Error("library counts", "err", err)
		writeErr(w, http.StatusInternalServerError, "could not summarise the library")
		return
	}

	// Measuring storage can be slow on a large S3 bucket, so a failure here
	// degrades to "unknown" rather than failing the whole summary.
	if used, err := a.Storage.UsedBytes(r.Context()); err == nil {
		counts.StorageBytes = used
	} else {
		a.Log.Warn("could not measure storage", "err", err)
		counts.StorageBytes = -1
	}
	writeJSON(w, http.StatusOK, counts)
}

// export streams a ZIP of takes: the audio, plus a sidecar carrying the full
// recipe and what the provider reported.
//
// No tier, no cap, no watermark. Every market leader moved backwards on
// ownership inside a year — Udio suspended downloads of users' own tracks after
// a licensing deal — so this is the one thing that must never acquire a
// condition.
func (a *API) export(w http.ResponseWriter, r *http.Request) {
	var body struct {
		IDs []uuid.UUID `json:"ids"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	if len(body.IDs) == 0 {
		writeErr(w, http.StatusBadRequest, "name at least one take to export")
		return
	}
	if len(body.IDs) > maxExport {
		writeErr(w, http.StatusBadRequest,
			fmt.Sprintf("export at most %d takes at a time", maxExport))
		return
	}

	takes, err := a.Store.GenerationsByID(r.Context(), body.IDs)
	if err != nil {
		a.Log.Error("export lookup", "err", err)
		writeErr(w, http.StatusInternalServerError, "could not load those takes")
		return
	}
	if len(takes) == 0 {
		writeErr(w, http.StatusNotFound, "none of those takes exist")
		return
	}

	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", `attachment; filename="lyra-export.zip"`)

	zw := zip.NewWriter(w)
	defer zw.Close()

	for _, g := range takes {
		base := exportName(g)

		// The sidecar is written first and unconditionally: a take that failed
		// still has a recipe worth keeping, and a take whose audio has gone
		// missing should still export what is known about it.
		if err := writeSidecar(zw, base+".json", g); err != nil {
			a.Log.Error("export sidecar", "id", g.ID, "err", err)
			return
		}
		if g.AudioKey == nil {
			continue
		}

		obj, err := a.Storage.Open(r.Context(), *g.AudioKey)
		if err != nil {
			a.Log.Warn("export skipped missing audio", "id", g.ID, "err", err)
			continue
		}
		ext := "wav"
		if dot := strings.LastIndex(*g.AudioKey, "."); dot >= 0 {
			ext = strings.TrimPrefix((*g.AudioKey)[dot:], ".")
		}

		f, err := zw.Create(base + "." + ext)
		if err == nil {
			_, err = io.Copy(f, obj.Body)
		}
		obj.Body.Close()
		if err != nil {
			// Headers are long sent; the client will see a truncated archive,
			// which is the honest outcome of a mid-stream failure.
			a.Log.Error("export stream", "id", g.ID, "err", err)
			return
		}
	}
}

// exportName gives a file a name a person can read, prefixed by date so an
// unzipped folder sorts sensibly, and suffixed by id so nothing collides.
func exportName(g *store.Generation) string {
	slug := slugify(g.Prompt)
	if slug == "" {
		slug = "take"
	}
	return fmt.Sprintf("%s-%s-%s", g.CreatedAt.Format("2006-01-02"), slug, g.ID.String()[:8])
}

func slugify(s string) string {
	var b strings.Builder
	lastDash := true
	for _, r := range strings.ToLower(s) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
			lastDash = false
		case !lastDash && b.Len() < 48:
			b.WriteByte('-')
			lastDash = true
		}
		if b.Len() >= 48 {
			break
		}
	}
	return strings.Trim(b.String(), "-")
}

// requestedSeconds is what was asked for, which the params blob keeps because
// the stored duration_sec is what the provider actually produced.
func requestedSeconds(g *store.Generation) *float64 {
	var p struct {
		DurationSec float64 `json:"durationSec"`
	}
	if err := json.Unmarshal(g.Params, &p); err == nil && p.DurationSec > 0 {
		return &p.DurationSec
	}
	// A take that failed before the provider answered has no produced duration
	// either; nil is the honest value, not zero.
	return g.DurationSec
}

func writeSidecar(zw *zip.Writer, name string, g *store.Generation) error {
	f, err := zw.Create(name)
	if err != nil {
		return err
	}

	// The recipe carries every field POST /api/generations takes, so this file
	// is enough to re-issue the request that made the take. It used to omit
	// task, sourceId and the repaint range — so a repaint exported as an
	// ordinary generation, and replaying it produced a from-scratch take rather
	// than the eight seconds it actually replaced. Migration 0006 exists to
	// record exactly what was missing here.
	recipe := map[string]any{
		"prompt":      g.Prompt,
		"lyrics":      g.Lyrics,
		"provider":    g.Provider,
		"model":       g.Model,
		"seed":        g.Seed,
		"durationSec": requestedSeconds(g),
		"task":        g.Task,
		"params":      json.RawMessage(g.Params),
	}
	if g.RangeStartSec != nil {
		recipe["rangeStartSec"] = *g.RangeStartSec
	}
	if g.RangeEndSec != nil {
		recipe["rangeEndSec"] = *g.RangeEndSec
	}
	// Omitted when unset rather than written as zero: a repaint exported with
	// "strength": 0 would replay as "stay as close to the source as you can",
	// which is a request the original never made.
	if g.Strength != nil {
		recipe["strength"] = *g.Strength
	}
	if g.Avoid != "" {
		recipe["avoid"] = g.Avoid
	}
	if g.Instrumental {
		recipe["instrumental"] = true
	}
	if g.VocalLanguage != "" {
		recipe["vocalLanguage"] = g.VocalLanguage
	}

	sidecar := map[string]any{
		"id":        g.ID,
		"createdAt": g.CreatedAt.Format(time.RFC3339),
		"status":    g.Status,
		"recipe":    recipe,
		// What the provider said it actually did, which is the half nobody else
		// keeps and the reason this file exists at all.
		"reported": json.RawMessage(g.Meta),
		"lineage": map[string]any{
			"batchId": g.BatchID,
			// Two different relationships: rolled from, and made out of. Only
			// the second means the source's audio was an input, and dropping it
			// left an archive that could not say a file was derived at all.
			"parentId": g.ParentID,
			"sourceId": g.SourceID,
		},
		"produced": map[string]any{
			"durationSec":     g.DurationSec,
			"costEstimateUsd": g.CostEstimateUSD,
			"qualityRetries":  g.QualityRetries,
			"favourite":       g.Favourite,
		},
		"exportedBy": "lyra",
	}
	if g.Error != nil {
		sidecar["error"] = *g.Error
	}

	enc := json.NewEncoder(f)
	enc.SetIndent("", "  ")
	return enc.Encode(sidecar)
}

type cancelBody struct {
	IDs []uuid.UUID `json:"ids"`
	// BatchID stops a whole run, which is the case that matters: the money is
	// spent per take, and someone who mistyped a prompt wants all eight to stop.
	BatchID *uuid.UUID `json:"batchId"`
}

// cancelGenerations stops takes that have not finished yet.
//
// `canceled` has been a legal status since the first migration and is handled
// everywhere downstream — the CLI switches on it, the hub relays it, the prune
// queries count it — and nothing has ever set it. So the one moment a user can
// still act on a batch of eight at 300 seconds, between seeing the price and
// paying it, had no button behind it.
func (a *API) cancelGenerations(w http.ResponseWriter, r *http.Request) {
	var body cancelBody
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	if len(body.IDs) == 0 && body.BatchID == nil {
		writeErr(w, http.StatusBadRequest, "name some ids, or a batchId")
		return
	}

	var stopped int64
	var err error
	if body.BatchID != nil {
		stopped, err = a.Store.CancelBatch(r.Context(), *body.BatchID)
	} else {
		stopped, err = a.Store.CancelGenerations(r.Context(), body.IDs)
	}
	if err != nil {
		a.Log.Error("cancel generations", "err", err)
		writeErr(w, http.StatusInternalServerError, "could not stop those takes")
		return
	}

	// A running take stops at its next heartbeat rather than instantly, so the
	// caller is told what it asked for rather than what has already happened.
	writeJSON(w, http.StatusOK, map[string]any{"canceled": stopped})
}

type nameBody struct {
	Name string `json:"name"`
}

// setName renames a take. An empty or whitespace-only name clears it, which is
// how a caller undoes a rename without a second endpoint.
func (a *API) setName(w http.ResponseWriter, r *http.Request) {
	g, ok := a.load(w, r)
	if !ok {
		return
	}
	var body nameBody
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<14)).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON body")
		return
	}

	updated, err := a.Store.SetName(r.Context(), g.ID, body.Name)
	if err != nil {
		a.Log.Error("set name", "id", g.ID, "err", err)
		writeErr(w, http.StatusInternalServerError, "could not rename that take")
		return
	}
	writeJSON(w, http.StatusOK, withHint(updated))
}
