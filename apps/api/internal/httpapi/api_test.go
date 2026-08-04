package httpapi

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/ALen-404/lyra-music/apps/api/internal/provider"
	"github.com/ALen-404/lyra-music/apps/api/internal/store"
)

// params is the escape hatch that reaches model-specific knobs, and it is
// applied last so it wins. That also made it the way past every limit this
// endpoint applies: `{"durationSec":15,"params":{"duration":100000}}` passed the
// 300s cap and the model's own MaxSec and then asked a metered provider for
// twenty-eight hours of audio.
func TestReservedParamsAreRefused(t *testing.T) {
	refused := []string{
		"duration", "seed", "model", "task",
		"prompt", "lyrics", "repaint_start", "repaint_end",
		// Case is not a way around it.
		"Duration", "TASK",
	}
	for _, k := range refused {
		if got := reservedParam(map[string]any{k: 1}); got == "" {
			t.Errorf("params[%q] was allowed through", k)
		}
	}

	// The knobs the escape hatch exists for must still work — and so must
	// durationSec, which Lyra writes into every take's params itself and which
	// "roll again" and the audio verbs therefore hand straight back.
	allowed := map[string]any{
		"bpm": 92, "key_scale": "A minor", "time_signature": "4/4",
		"inference_steps": 8, "guidance_scale": 3.5,
		"durationSec": 15,
	}
	if got := reservedParam(allowed); got != "" {
		t.Errorf("params[%q] was refused, but it is exactly what params is for", got)
	}
	if got := reservedParam(nil); got != "" {
		t.Errorf("empty params returned %q", got)
	}
}

// The export is the artifact the ownership promise rests on: "audio plus a
// sidecar carrying the full recipe". This asserts that "full" means every field
// POST /api/generations would need to issue the same request again — the
// sidecar used to describe a repaint as an ordinary generation, so replaying it
// produced a from-scratch take instead of the eight seconds it replaced, and
// nothing named the take it was made out of.
func TestSidecarCanReissueARepaint(t *testing.T) {
	start, end := 12.0, 20.0
	produced, cost := 8.0, 0.012
	source, parent, batch := uuid.New(), uuid.New(), uuid.New()

	g := &store.Generation{
		ID:              uuid.New(),
		Prompt:          "warm pad",
		Lyrics:          "[verse]\nsomething",
		Provider:        "acestep",
		Model:           "acestep-v15-turbo",
		Status:          store.StatusSucceeded,
		Seed:            ptr(int64(4242)),
		Params:          []byte(`{"durationSec":30,"bpm":92}`),
		Meta:            []byte(`{"provider":"acestep","seedUsed":"4242"}`),
		Task:            "repaint",
		SourceID:        &source,
		ParentID:        &parent,
		BatchID:         &batch,
		RangeStartSec:   &start,
		RangeEndSec:     &end,
		DurationSec:     &produced,
		CostEstimateUSD: &cost,
		QualityRetries:  1,
		Favourite:       true,
		CreatedAt:       time.Unix(0, 0).UTC(),
	}

	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	if err := writeSidecar(zw, "take.json", g); err != nil {
		t.Fatalf("writeSidecar: %v", err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}

	zr, err := zip.NewReader(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
	if err != nil {
		t.Fatal(err)
	}
	f, err := zr.File[0].Open()
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()

	var out map[string]any
	if err := json.NewDecoder(f).Decode(&out); err != nil {
		t.Fatalf("the sidecar is not valid JSON: %v", err)
	}

	recipe, _ := out["recipe"].(map[string]any)
	// Exactly the fields createGenerationBody needs to run this again.
	for key, want := range map[string]any{
		"prompt":        "warm pad",
		"provider":      "acestep",
		"model":         "acestep-v15-turbo",
		"seed":          float64(4242),
		"durationSec":   float64(30), // requested, not the 8s a repaint produced
		"task":          "repaint",
		"rangeStartSec": 12.0,
		"rangeEndSec":   20.0,
	} {
		if got := recipe[key]; got != want {
			t.Errorf("recipe[%q] = %v, want %v", key, got, want)
		}
	}

	lineage, _ := out["lineage"].(map[string]any)
	if lineage["sourceId"] != source.String() {
		t.Errorf("the archive cannot say this file was made out of another take: %v", lineage["sourceId"])
	}
	if lineage["parentId"] != parent.String() {
		t.Errorf("lineage[parentId] = %v", lineage["parentId"])
	}

	produced2, _ := out["produced"].(map[string]any)
	if produced2["costEstimateUsd"] != 0.012 {
		t.Errorf("what it cost was not exported: %v", produced2["costEstimateUsd"])
	}
	if produced2["qualityRetries"] != float64(1) {
		t.Errorf("the rerolls were not exported: %v", produced2["qualityRetries"])
	}

	// The provider's own report survives verbatim; it is why the file exists.
	reported, _ := out["reported"].(map[string]any)
	if reported["seedUsed"] != "4242" {
		t.Errorf("the provider's report did not survive: %v", reported)
	}
}

func ptr[T any](v T) *T { return &v }

// A knob a model cannot read is refused rather than dropped.
//
// Dropping it is the failure this project keeps finding in other people's
// clients and in its own past: the caller said something, the row records that
// they said it, and nothing about the audio is different. The request is small
// enough to check, so it gets checked.
func TestAKnobTheModelCannotReadIsRefused(t *testing.T) {
	deaf := provider.Model{ID: "plain", Label: "Plain"}
	listening := provider.Model{
		ID: "full", Label: "Full",
		Tasks: []provider.Task{provider.TaskRepaint, provider.TaskCover},
		Knobs: []provider.Knob{provider.KnobStrength, provider.KnobAvoid},
	}

	if deaf.Honours(provider.KnobStrength) || deaf.Honours(provider.KnobAvoid) {
		t.Error("a model that declared no knobs claims to honour one")
	}
	if !listening.Honours(provider.KnobStrength) || !listening.Honours(provider.KnobAvoid) {
		t.Error("a model that declared its knobs does not honour them")
	}
	// Declaring a task is not declaring a knob. The two are separate promises,
	// and a model can perform a verb without exposing a dial for it.
	partial := provider.Model{
		ID: "verbs-only", Label: "Verbs only",
		Tasks: []provider.Task{provider.TaskRepaint},
	}
	if partial.Honours(provider.KnobStrength) {
		t.Error("supporting repaint was read as supporting the dial")
	}
}

// The parameters the dial resolves to are Lyra's to write, so the escape hatch
// must not be able to set them behind its back — `params:{"repaint_strength":1}`
// on a request that also carries strength would have two answers, and the one
// the row records would lose.
func TestTheDialsUnderlyingParamsAreReserved(t *testing.T) {
	for _, k := range []string{
		"repaint_strength", "repaint_mode", "audio_cover_strength",
		"lm_negative_prompt", "repainting_start", "repainting_end",
		// Case is not a way around it, here either.
		"Repaint_Strength", "LM_NEGATIVE_PROMPT",
	} {
		if got := reservedParam(map[string]any{k: 1}); got == "" {
			t.Errorf("params[%q] was allowed through, and would overwrite the field Lyra validated", k)
		}
	}
}

// Nil and zero are different requests, and a sidecar that cannot tell them
// apart replays as something the user never asked for.
func TestTheSidecarKeepsAnAbsentDialAbsent(t *testing.T) {
	base := func() *store.Generation {
		return &store.Generation{
			ID: uuid.New(), Prompt: "warm pad", Provider: "mock", Model: "sine",
			Status: store.StatusSucceeded, Seed: ptr(int64(1)),
			Params: []byte(`{"durationSec":10}`), Meta: []byte(`{}`),
			Task: "repaint", CreatedAt: time.Unix(0, 0).UTC(),
		}
	}
	read := func(t *testing.T, g *store.Generation) map[string]any {
		t.Helper()
		var buf bytes.Buffer
		zw := zip.NewWriter(&buf)
		if err := writeSidecar(zw, "take.json", g); err != nil {
			t.Fatalf("writeSidecar: %v", err)
		}
		if err := zw.Close(); err != nil {
			t.Fatal(err)
		}
		zr, err := zip.NewReader(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
		if err != nil {
			t.Fatal(err)
		}
		f, err := zr.File[0].Open()
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		var out map[string]any
		if err := json.NewDecoder(f).Decode(&out); err != nil {
			t.Fatal(err)
		}
		recipe, _ := out["recipe"].(map[string]any)
		return recipe
	}

	unset := read(t, base())
	if _, said := unset["strength"]; said {
		t.Error("a take with no dial exported one, so replaying it would ask to stay put")
	}
	if _, said := unset["avoid"]; said {
		t.Error("a take with nothing to avoid exported an avoid")
	}

	g := base()
	zero := 0.0
	g.Strength, g.Avoid = &zero, "drums"
	set := read(t, g)
	if set["strength"] != 0.0 {
		t.Errorf("recipe.strength = %v, want 0 — asking to stay put must survive the round trip", set["strength"])
	}
	if set["avoid"] != "drums" {
		t.Errorf("recipe.avoid = %v", set["avoid"])
	}
}
