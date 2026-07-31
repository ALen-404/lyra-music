// Package audio makes cheap assertions about generated output before Lyra
// calls a generation successful.
//
// The failure this exists for is a job that reports success and returns
// silence, or a truncated file, or nothing at all. Every provider can do this
// and none of them tell you; on a metered provider the user has already paid.
//
// Deliberately pure Go: the API image is distroless and static, and adding
// ffmpeg to it would trade a several-hundred-megabyte dependency for checks
// that a few hundred lines can make. The cost is that only PCM WAV is analysed
// in full — see Report.Analysed.
package audio

import (
	"encoding/binary"
	"fmt"
	"io"
)

// Report is what could be determined about a stream while it was being copied.
type Report struct {
	// Analysed is false when the format was not one we can decode, in which
	// case only Bytes is meaningful and the sample-level checks are skipped.
	Analysed bool
	Format   string
	Bytes    int64

	SampleRate  int
	Channels    int
	Frames      int64
	DurationSec float64

	// Peak is the largest absolute sample amplitude, 0 to 1.
	Peak float64
	// NonFinite is set if a sample decoded to something that is not a number,
	// which is the signature of NaN latents reaching the muxer.
	NonFinite bool
}

// Problem describes a failed assertion in terms a person can act on.
type Problem struct {
	Reason string
	Detail string
}

func (p *Problem) Error() string { return p.Reason + ": " + p.Detail }

// silenceFloor is the peak amplitude below which output is treated as silence.
// Roughly -60 dBFS: quiet enough that no intentional master lands under it,
// loud enough that dither and a noise floor do not trip it.
const silenceFloor = 0.001

// minDurationRatio is how much shorter than requested a take may be before it
// counts as truncated. Models routinely round a duration down by a beat or
// pad the tail, so the tolerance is generous on purpose; this is aimed at the
// two-second stub, not the 14.6-second take of a 15-second request.
const minDurationRatio = 0.5

// Check applies the assertions. requestedSec may be 0 when nothing was asked for.
func (r Report) Check(requestedSec float64) error {
	if r.Bytes == 0 {
		return &Problem{"the provider returned an empty file", "0 bytes"}
	}

	if !r.Analysed {
		// Not a format we decode. A few hundred bytes cannot be audio, but
		// beyond that we decline to guess rather than fail a good take.
		if r.Bytes < 1024 {
			return &Problem{
				"the provider returned a file too small to be audio",
				fmt.Sprintf("%d bytes of %s", r.Bytes, r.Format),
			}
		}
		return nil
	}

	if r.Frames == 0 {
		return &Problem{"the audio contains no samples", "header present, body empty"}
	}
	if r.NonFinite {
		return &Problem{
			"the audio contains invalid samples",
			"usually a failed generation that was written out anyway",
		}
	}
	if r.Peak < silenceFloor {
		return &Problem{
			"the audio is silent",
			fmt.Sprintf("peak amplitude %.5f, below the %.3f floor", r.Peak, silenceFloor),
		}
	}
	if requestedSec > 0 && r.DurationSec < requestedSec*minDurationRatio {
		return &Problem{
			"the audio is much shorter than requested",
			fmt.Sprintf("%.1fs of a requested %.0fs", r.DurationSec, requestedSec),
		}
	}
	return nil
}

// Inspector wraps a reader and analyses the bytes as they pass through, so the
// audio is checked without buffering it or reading it back out of storage.
type Inspector struct {
	src io.Reader

	bytes int64
	// wav is nil until a RIFF/WAVE header has been recognised.
	wav *wavState
	// head accumulates the leading bytes until the format is known.
	head []byte
	done bool
}

func NewInspector(src io.Reader) *Inspector {
	return &Inspector{src: src, head: make([]byte, 0, 64)}
}

func (in *Inspector) Read(p []byte) (int, error) {
	n, err := in.src.Read(p)
	if n > 0 {
		in.bytes += int64(n)
		in.consume(p[:n])
	}
	return n, err
}

// maxHeader bounds the sniffing buffer. A RIFF header can carry LIST or other
// chunks before "data", so 12 bytes is not always enough; 8 KiB is far more
// than any real header and keeps the buffer irrelevant next to the audio.
const maxHeader = 8 << 10

func (in *Inspector) consume(b []byte) {
	if in.wav != nil {
		in.wav.consume(b)
		return
	}
	if in.done {
		return
	}

	// head holds every byte seen so far, so detection can replay from it alone
	// and no byte is counted twice.
	in.head = append(in.head, b...)
	if len(in.head) < 12 {
		return
	}

	if st := parseWAVHeader(in.head); st != nil {
		in.wav = st
		in.wav.consume(in.head[st.headerLen:])
		in.head = nil
		return
	}

	// Not a WAV, or a header still arriving. Give up once it is implausibly long.
	if len(in.head) >= maxHeader {
		in.done = true
		in.head = in.head[:64] // keep just enough for sniff()
	}
}

// Report finalises the analysis. Call it after the stream has been fully read.
func (in *Inspector) Report() Report {
	r := Report{Bytes: in.bytes, Format: "unknown"}
	if in.wav == nil {
		if len(in.head) >= 3 {
			r.Format = sniff(in.head)
		}
		return r
	}

	w := in.wav
	r.Analysed = true
	r.Format = "wav"
	r.SampleRate = w.sampleRate
	r.Channels = w.channels
	r.Peak = w.peak
	r.NonFinite = w.nonFinite

	if w.channels > 0 && w.bitsPerSample > 0 {
		frameBytes := int64(w.channels) * int64(w.bitsPerSample/8)
		if frameBytes > 0 {
			r.Frames = w.dataBytes / frameBytes
		}
	}
	if w.sampleRate > 0 {
		r.DurationSec = float64(r.Frames) / float64(w.sampleRate)
	}
	return r
}

// sniff names a container for the error message. It does not need to be
// exhaustive — it exists so "too small to be audio" can say what it saw.
func sniff(b []byte) string {
	switch {
	case len(b) >= 4 && string(b[:4]) == "fLaC":
		return "flac"
	case len(b) >= 4 && string(b[:4]) == "OggS":
		return "ogg"
	case len(b) >= 3 && string(b[:3]) == "ID3":
		return "mp3"
	case len(b) >= 2 && b[0] == 0xFF && b[1]&0xE0 == 0xE0:
		return "mp3"
	case len(b) >= 12 && string(b[4:8]) == "ftyp":
		return "mp4"
	}
	return "unknown"
}

type wavState struct {
	headerLen     int
	sampleRate    int
	channels      int
	bitsPerSample int

	dataBytes int64
	peak      float64
	nonFinite bool

	// carry holds bytes of a sample that straddled a read boundary.
	carry []byte
}

// parseWAVHeader walks the RIFF chunk list to the start of the data chunk.
// Returns nil unless the buffer holds a complete, usable header.
func parseWAVHeader(b []byte) *wavState {
	if len(b) < 12 || string(b[0:4]) != "RIFF" || string(b[8:12]) != "WAVE" {
		return nil
	}

	st := &wavState{}
	pos := 12
	for pos+8 <= len(b) {
		id := string(b[pos : pos+4])
		size := int(binary.LittleEndian.Uint32(b[pos+4 : pos+8]))
		body := pos + 8

		switch id {
		case "fmt ":
			if body+16 > len(b) {
				return nil // header split across reads; give up rather than guess
			}
			st.channels = int(binary.LittleEndian.Uint16(b[body+2 : body+4]))
			st.sampleRate = int(binary.LittleEndian.Uint32(b[body+4 : body+8]))
			st.bitsPerSample = int(binary.LittleEndian.Uint16(b[body+14 : body+16]))
		case "data":
			st.headerLen = body
			if st.sampleRate == 0 || st.channels == 0 || st.bitsPerSample == 0 {
				return nil
			}
			return st
		}

		if size <= 0 {
			return nil
		}
		pos = body + size
		if size%2 == 1 {
			pos++ // RIFF chunks are word-aligned
		}
	}
	return nil
}

// consume folds a run of sample bytes into the running peak.
//
// Only 16-bit PCM is decoded sample-by-sample; it is what every provider we
// call actually emits. Other depths still yield a byte count and duration, so
// the empty-file and truncation checks keep working.
func (w *wavState) consume(b []byte) {
	w.dataBytes += int64(len(b))
	if w.bitsPerSample != 16 {
		return
	}

	if len(w.carry) > 0 {
		need := 2 - len(w.carry)
		if need > len(b) {
			w.carry = append(w.carry, b...)
			return
		}
		w.carry = append(w.carry, b[:need]...)
		w.foldSample(w.carry)
		w.carry = w.carry[:0]
		b = b[need:]
	}

	n := len(b) - len(b)%2
	for i := 0; i < n; i += 2 {
		w.foldSample(b[i : i+2])
	}
	if rest := b[n:]; len(rest) > 0 {
		w.carry = append(w.carry[:0], rest...)
	}
}

func (w *wavState) foldSample(pair []byte) {
	v := int16(binary.LittleEndian.Uint16(pair))
	amp := float64(v)
	if amp < 0 {
		amp = -amp
	}
	amp /= 32768
	if amp > w.peak {
		w.peak = amp
	}
}
