package audio

import (
	"bytes"
	"encoding/binary"
	"io"
	"math"
	"testing"
)

// wav builds a 16-bit mono PCM WAV whose samples come from gen.
func wav(sampleRate, frames int, gen func(i int) int16) []byte {
	var b bytes.Buffer
	dataSize := frames * 2

	b.WriteString("RIFF")
	binary.Write(&b, binary.LittleEndian, uint32(36+dataSize))
	b.WriteString("WAVEfmt ")
	binary.Write(&b, binary.LittleEndian, uint32(16))
	binary.Write(&b, binary.LittleEndian, uint16(1))
	binary.Write(&b, binary.LittleEndian, uint16(1))
	binary.Write(&b, binary.LittleEndian, uint32(sampleRate))
	binary.Write(&b, binary.LittleEndian, uint32(sampleRate*2))
	binary.Write(&b, binary.LittleEndian, uint16(2))
	binary.Write(&b, binary.LittleEndian, uint16(16))
	b.WriteString("data")
	binary.Write(&b, binary.LittleEndian, uint32(dataSize))

	for i := 0; i < frames; i++ {
		binary.Write(&b, binary.LittleEndian, gen(i))
	}
	return b.Bytes()
}

func loud(i int) int16 {
	return int16(math.Sin(float64(i)/20) * 20000)
}

func silent(int) int16 { return 0 }

// inspect runs data through an Inspector in chunks, mimicking a network stream
// so that samples and headers straddle read boundaries.
func inspect(t *testing.T, data []byte, chunk int) Report {
	t.Helper()
	in := NewInspector(&chunkedReader{data: data, chunk: chunk})
	if _, err := io.Copy(io.Discard, in); err != nil {
		t.Fatalf("copy: %v", err)
	}
	return in.Report()
}

type chunkedReader struct {
	data  []byte
	chunk int
	pos   int
}

func (c *chunkedReader) Read(p []byte) (int, error) {
	if c.pos >= len(c.data) {
		return 0, io.EOF
	}
	n := c.chunk
	if n > len(p) {
		n = len(p)
	}
	if c.pos+n > len(c.data) {
		n = len(c.data) - c.pos
	}
	copy(p, c.data[c.pos:c.pos+n])
	c.pos += n
	return n, nil
}

func TestGoodAudioPasses(t *testing.T) {
	// Odd chunk sizes are the point: a 16-bit sample split across two reads is
	// the bug this analyser is most likely to have.
	for _, chunk := range []int{1, 3, 7, 512, 1 << 16} {
		r := inspect(t, wav(44100, 44100*5, loud), chunk)

		if !r.Analysed {
			t.Fatalf("chunk %d: not analysed", chunk)
		}
		if r.SampleRate != 44100 || r.Channels != 1 {
			t.Errorf("chunk %d: got %d Hz / %d ch", chunk, r.SampleRate, r.Channels)
		}
		if math.Abs(r.DurationSec-5) > 0.01 {
			t.Errorf("chunk %d: duration %.3f, want 5", chunk, r.DurationSec)
		}
		if r.Peak < 0.5 {
			t.Errorf("chunk %d: peak %.3f, want a loud signal", chunk, r.Peak)
		}
		if err := r.Check(5); err != nil {
			t.Errorf("chunk %d: rejected good audio: %v", chunk, err)
		}
	}
}

func TestSilenceIsRejected(t *testing.T) {
	r := inspect(t, wav(44100, 44100*5, silent), 4096)
	if r.Peak != 0 {
		t.Fatalf("peak %.5f, want 0", r.Peak)
	}
	err := r.Check(5)
	if err == nil {
		t.Fatal("silent audio was accepted")
	}
	var p *Problem
	if !asProblem(err, &p) || p.Reason != "the audio is silent" {
		t.Fatalf("unexpected problem: %v", err)
	}
}

func TestTruncatedAudioIsRejected(t *testing.T) {
	// One second delivered against a fifteen-second request.
	r := inspect(t, wav(44100, 44100, loud), 4096)
	if err := r.Check(15); err == nil {
		t.Fatal("truncated audio was accepted")
	}
	// The same file is fine when that is what was asked for.
	if err := r.Check(1); err != nil {
		t.Fatalf("rejected a take that matched its request: %v", err)
	}
}

func TestEmptyAndTinyFiles(t *testing.T) {
	if err := (Report{Bytes: 0}).Check(5); err == nil {
		t.Error("empty file was accepted")
	}
	if err := (Report{Bytes: 12, Format: "mp3"}).Check(5); err == nil {
		t.Error("12-byte file was accepted")
	}
}

func TestUnknownFormatIsNotGuessedAt(t *testing.T) {
	// An MP3 cannot be decoded here, and a plausible one must not be failed
	// just because we cannot see inside it.
	data := append([]byte("ID3\x04\x00\x00\x00\x00\x00\x00"), bytes.Repeat([]byte{0x5A}, 4096)...)
	r := inspect(t, data, 256)

	if r.Analysed {
		t.Fatal("claimed to have analysed an mp3")
	}
	if r.Format != "mp3" {
		t.Errorf("format %q, want mp3", r.Format)
	}
	if err := r.Check(15); err != nil {
		t.Errorf("rejected an undecodable but plausible file: %v", err)
	}
}

func TestHeaderWithExtraChunks(t *testing.T) {
	// Real encoders put LIST/INFO ahead of "data"; the parser has to walk past it.
	good := wav(44100, 44100, loud)
	var b bytes.Buffer
	b.Write(good[:12])
	b.WriteString("LIST")
	binary.Write(&b, binary.LittleEndian, uint32(4))
	b.WriteString("INFO")
	b.Write(good[12:])

	// RIFF size is now stale, which the parser must not depend on.
	r := inspect(t, b.Bytes(), 333)
	if !r.Analysed {
		t.Fatal("failed to parse a header with a LIST chunk")
	}
	if math.Abs(r.DurationSec-1) > 0.01 {
		t.Errorf("duration %.3f, want 1", r.DurationSec)
	}
}

func asProblem(err error, out **Problem) bool {
	p, ok := err.(*Problem)
	if ok {
		*out = p
	}
	return ok
}
