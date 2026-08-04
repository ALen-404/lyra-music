package provider

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"math"
	"time"
)

// Mock synthesises a chord locally instead of calling anything. It exists so
// that `docker compose up` produces audible output with zero API keys, and so
// the queue, progress stream, and storage path can be exercised in tests and CI
// without spending money.
//
// It is always configured, and deliberately last in the registry so a real
// provider is chosen by default when one is available.
type Mock struct {
	// Speed divides the simulated work time. Tests set it high to avoid waiting.
	Speed float64
}

func NewMock() *Mock { return &Mock{Speed: 1} }

// free is addressable so Model.CostPerRunUSD can point at it. The mock runs
// locally, so zero here is a fact rather than a missing value.
var free = 0.0

func (m *Mock) Name() string     { return "mock" }
func (m *Mock) Configured() bool { return true }

func (m *Mock) Models() []Model {
	return []Model{{
		ID:    "sine",
		Label: "Mock (offline sine chord)",
		Description: "Generates a chord locally. No API key, no network, " +
			"no cost — for trying the app out and for tests.",
		MaxSec:         60,
		SupportsLyrics: false,
		CostPerRunUSD:  &free,
		// The mock implements every verb so the whole path is exercisable with
		// no GPU and no key. It is the reference implementation of the contract.
		Tasks: []Task{TaskExtend, TaskRepaint, TaskCover},
		Knobs: []Knob{KnobStrength, KnobAvoid},
	}}
}

func (m *Mock) Generate(ctx context.Context, req Request, onProgress func(Progress)) (*Result, error) {
	dur := req.DurationSec
	if dur <= 0 || dur > 60 {
		dur = 10
	}

	speed := m.Speed
	if speed <= 0 {
		speed = 1
	}
	// Fake a few seconds of work so progress reporting is observable.
	step := time.Duration(float64(300*time.Millisecond) / speed)

	for pct := 10; pct < 100; pct += 15 {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(step):
		}
		onProgress(Progress{Percent: float64(pct), Message: "synthesising"})
	}

	if req.Task.ActsOnAudio() {
		return m.act(ctx, req, dur)
	}

	// The seed genuinely determines the output: the same seed renders
	// byte-identical audio, a different one renders an audibly different chord.
	// That makes the mock a real test of the seed plumbing rather than a stub
	// that ignores it.
	var seed int64
	if req.Seed != nil {
		seed = *req.Seed
	}
	root, quality := chordFromSeed(seed)
	meta := buildMeta(seed, root, quality, req.Extra)
	echoAvoid(meta, req)

	// Extra["mockFailure"] makes the mock emit output that should fail Lyra's
	// own audio assertions, so that safety net is testable without waiting for
	// a real provider to misbehave.
	switch req.Extra["mockFailure"] {
	case "silence":
		return &Result{
			Audio:       io.NopCloser(bytes.NewReader(silentWAV(dur))),
			ContentType: "audio/wav", Ext: "wav", DurationSec: dur, Meta: meta,
		}, nil
	case "truncated":
		return &Result{
			Audio:       io.NopCloser(bytes.NewReader(sineChordWAV(dur*0.1, root, quality))),
			ContentType: "audio/wav", Ext: "wav", DurationSec: dur, Meta: meta,
		}, nil
	case "empty":
		return &Result{
			Audio:       io.NopCloser(bytes.NewReader(nil)),
			ContentType: "audio/wav", Ext: "wav", DurationSec: dur, Meta: meta,
		}, nil
	}

	return &Result{
		Audio:       io.NopCloser(bytes.NewReader(sineChordWAV(dur, root, quality))),
		ContentType: "audio/wav",
		Ext:         "wav",
		DurationSec: dur,
		Meta:        meta,
	}, nil
}

// act performs a task against source audio. The mock does not decode the
// source — it produces new audio and reports what it was asked to do — but it
// does read the source to the end, so a provider that never consumes its input
// cannot pass these tests.
func (m *Mock) act(ctx context.Context, req Request, dur float64) (*Result, error) {
	if req.Source == nil {
		return nil, fmt.Errorf("task %q needs source audio and none was supplied", req.Task)
	}

	src, err := req.Source(ctx)
	if err != nil {
		return nil, fmt.Errorf("open source audio: %w", err)
	}
	defer src.Close()

	consumed, err := io.Copy(io.Discard, src)
	if err != nil {
		return nil, fmt.Errorf("read source audio: %w", err)
	}

	var seed int64
	if req.Seed != nil {
		seed = *req.Seed
	}
	root, quality := chordFromSeed(seed)

	// Each verb changes the output in a way a test can assert on.
	out := dur
	switch req.Task {
	case TaskExtend:
		// The whole track comes back, source and continuation together, which is
		// what the real provider does — a repaint returns the blended result,
		// not just the span it painted. The mock returning only the new tail
		// would have let the length assertion pass against the wrong number.
		out = dur
		if req.SourceDurationSec > 0 && dur <= req.SourceDurationSec {
			// A caller that asked for no growth still gets a longer file, so a
			// test can tell "extended" from "did nothing" without the API's
			// validation in front of it.
			out = req.SourceDurationSec + 5
		}
	case TaskRepaint:
		if req.RangeEndSec > req.RangeStartSec {
			out = req.RangeEndSec - req.RangeStartSec
		}
		// How far it travels, audibly. 0 lands on the chord this seed would
		// have given on its own; 1 is a quarter above it. A caller can hear
		// the dial move without a GPU, which is the only reason the mock
		// exists.
		root *= 1 + 0.25*strengthOr(req.Strength, 0.5)
	case TaskCover:
		// Same length, different performance — and how different is the dial.
		// Nil is 1, which is what this returned before there was one.
		root *= 1 + 0.5*strengthOr(req.Strength, 1)
	}

	meta := buildMeta(seed, root, quality, req.Extra)
	meta["task"] = string(req.Task)
	meta["sourceBytes"] = consumed
	if req.Task == TaskRepaint {
		meta["repaintedFrom"] = req.RangeStartSec
		meta["repaintedTo"] = req.RangeEndSec
	}
	if req.Task == TaskExtend {
		meta["continuedFrom"] = req.SourceDurationSec
		meta["continuedTo"] = out
	}
	// Echoed for the same reason Extra is: a provider that quietly ignores a
	// knob is indistinguishable from one that reads it unless it says so.
	// Only where it was actually read: generating from scratch has no source to
	// be near, so a strength recorded there would be a claim about nothing.
	if req.Strength != nil {
		meta["strength"] = *req.Strength
	}
	echoAvoid(meta, req)

	return &Result{
		Audio:       io.NopCloser(bytes.NewReader(sineChordWAV(out, root, quality))),
		ContentType: "audio/wav",
		Ext:         "wav",
		DurationSec: out,
		Meta:        meta,
	}, nil
}

// echoAvoid records that a negative prompt arrived, on every path.
//
// A sine chord cannot avoid anything, and the key says so: what was received,
// not what was honoured. That distinction is the point — it proves the value
// crossed the boundary without claiming the audio reflects it.
func echoAvoid(meta map[string]any, req Request) {
	if req.Avoid != "" {
		meta["avoidReceived"] = req.Avoid
	}
}

// strengthOr resolves a nil dial to the model's own default. Nil and zero are
// different requests — zero says "stay as close as you can" — so they must not
// collapse into each other on the way in.
func strengthOr(s *float64, dflt float64) float64 {
	if s == nil {
		return dflt
	}
	return *s
}

// buildMeta reports what this run actually did. It echoes Extra back so the
// caller-supplied-parameter path is observable end to end — without this, a
// provider that silently ignored Extra would look identical to one that used it.
func buildMeta(seed int64, root float64, quality string, extra map[string]any) map[string]any {
	meta := map[string]any{
		"provider":   "mock",
		"seedUsed":   seed,
		"rootHz":     math.Round(root*100) / 100,
		"quality":    quality,
		"sampleRate": 44100,
	}
	if len(extra) > 0 {
		meta["extraReceived"] = extra
	}
	return meta
}

// silentWAV is a well-formed file containing nothing audible — the exact shape
// of the failure that matters, since it reports success at every other layer.
func silentWAV(durationSec float64) []byte {
	return sineChordWAV(durationSec, 0, "minor")
}

// chordFromSeed maps a seed to a root frequency and a chord quality, so that
// distinct seeds are distinguishable by ear as well as by byte comparison.
func chordFromSeed(seed int64) (rootHz float64, quality string) {
	if seed < 0 {
		seed = -seed
	}
	semitone := seed % 12
	// A2 = 110 Hz, transposed by an equal-tempered semitone count.
	rootHz = 110 * math.Pow(2, float64(semitone)/12)
	if (seed/12)%2 == 0 {
		return rootHz, "minor"
	}
	return rootHz, "major"
}

// sineChordWAV renders a triad as a 16-bit mono PCM WAV, with a short fade in
// and out so playback does not click.
func sineChordWAV(durationSec, rootHz float64, quality string) []byte {
	const sampleRate = 44100
	frames := int(durationSec * sampleRate)

	third := 3.0 // minor
	if quality == "major" {
		third = 4.0
	}
	freqs := []float64{
		rootHz,
		rootHz * math.Pow(2, third/12),
		rootHz * math.Pow(2, 7.0/12),
	}
	fade := int(0.05 * sampleRate)

	var buf bytes.Buffer
	dataSize := frames * 2

	buf.WriteString("RIFF")
	binary.Write(&buf, binary.LittleEndian, uint32(36+dataSize))
	buf.WriteString("WAVEfmt ")
	binary.Write(&buf, binary.LittleEndian, uint32(16)) // fmt chunk size
	binary.Write(&buf, binary.LittleEndian, uint16(1))  // PCM
	binary.Write(&buf, binary.LittleEndian, uint16(1))  // mono
	binary.Write(&buf, binary.LittleEndian, uint32(sampleRate))
	binary.Write(&buf, binary.LittleEndian, uint32(sampleRate*2)) // byte rate
	binary.Write(&buf, binary.LittleEndian, uint16(2))            // block align
	binary.Write(&buf, binary.LittleEndian, uint16(16))           // bits per sample
	buf.WriteString("data")
	binary.Write(&buf, binary.LittleEndian, uint32(dataSize))

	for i := 0; i < frames; i++ {
		t := float64(i) / sampleRate

		var sample float64
		for _, f := range freqs {
			sample += math.Sin(2 * math.Pi * f * t)
		}
		sample /= float64(len(freqs))

		// A slow swell and a pulse, so the rendered waveform shows dynamics
		// rather than a flat brick. The mock is the first audio most people
		// see here, and a waveform that never moves demonstrates nothing.
		gain := 0.55 + 0.45*math.Sin(2*math.Pi*t/8)
		gain *= 0.75 + 0.25*math.Pow(math.Abs(math.Sin(2*math.Pi*t*1.2)), 0.35)

		if i < fade {
			gain *= float64(i) / float64(fade)
		} else if rem := frames - i; rem < fade {
			gain *= float64(rem) / float64(fade)
		}

		binary.Write(&buf, binary.LittleEndian, int16(sample*gain*0.35*math.MaxInt16))
	}

	return buf.Bytes()
}
