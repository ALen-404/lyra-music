package provider

import (
	"bytes"
	"context"
	"encoding/binary"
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

	return &Result{
		Audio:       io.NopCloser(bytes.NewReader(sineChordWAV(dur))),
		ContentType: "audio/wav",
		Ext:         "wav",
		DurationSec: dur,
	}, nil
}

// sineChordWAV renders an A-minor triad as a 16-bit mono PCM WAV, with a short
// fade in and out so playback does not click.
func sineChordWAV(durationSec float64) []byte {
	const sampleRate = 44100
	frames := int(durationSec * sampleRate)
	freqs := []float64{220.0, 261.63, 329.63} // A3, C4, E4
	fade := int(0.05 * sampleRate)

	var buf bytes.Buffer
	dataSize := frames * 2

	buf.WriteString("RIFF")
	binary.Write(&buf, binary.LittleEndian, uint32(36+dataSize))
	buf.WriteString("WAVEfmt ")
	binary.Write(&buf, binary.LittleEndian, uint32(16))       // fmt chunk size
	binary.Write(&buf, binary.LittleEndian, uint16(1))        // PCM
	binary.Write(&buf, binary.LittleEndian, uint16(1))        // mono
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

		gain := 1.0
		if i < fade {
			gain = float64(i) / float64(fade)
		} else if rem := frames - i; rem < fade {
			gain = float64(rem) / float64(fade)
		}

		binary.Write(&buf, binary.LittleEndian, int16(sample*gain*0.35*math.MaxInt16))
	}

	return buf.Bytes()
}
