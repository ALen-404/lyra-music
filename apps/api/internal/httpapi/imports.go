package httpapi

import (
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"strings"

	"github.com/google/uuid"

	"github.com/ALen-404/lyra-music/apps/api/internal/audio"
	"github.com/ALen-404/lyra-music/apps/api/internal/store"
)

// maxImportBytes caps one upload. Generously above a long WAV, well below
// anything that would be a way to fill an operator's disk with one request.
const maxImportBytes = 200 << 20

// importedFormats are the extensions Lyra will store. The list is short on
// purpose: a provider that is handed something it cannot decode fails a minute
// later with the provider's error rather than at the moment the user can act.
var importedFormats = map[string]bool{
	".wav": true, ".mp3": true, ".flac": true, ".ogg": true,
	".opus": true, ".m4a": true, ".aac": true,
}

// importAudio takes a file the user brought and records it as a take.
//
// Every repair workflow in every comparable tool begins with an audio file the
// user already has — the demo a client already approved, the track they want to
// extend, the recording they want covered. Until now nothing in this product
// accepted one: every verb that acts on audio could only act on a take Lyra had
// generated itself, which excluded the case that matters most.
func (a *API) importAudio(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseMultipartForm(32 << 20); err != nil {
		writeErr(w, http.StatusBadRequest, "send the audio as multipart/form-data")
		return
	}

	file, header, err := r.FormFile("file")
	if err != nil {
		writeErr(w, http.StatusBadRequest, "no file was sent under the field name \"file\"")
		return
	}
	defer file.Close()

	if header.Size > maxImportBytes {
		writeErr(w, http.StatusRequestEntityTooLarge, fmt.Sprintf(
			"that file is %s; the limit is %s",
			formatBytes(header.Size), formatBytes(maxImportBytes)))
		return
	}

	ext := strings.ToLower(filepath.Ext(header.Filename))
	if !importedFormats[ext] {
		writeErr(w, http.StatusUnsupportedMediaType, fmt.Sprintf(
			"%q is not an audio file Lyra stores. Try wav, mp3, flac, ogg, opus, m4a or aac.",
			header.Filename))
		return
	}

	// The same inspector the worker runs on a generated take, for the same
	// reason: an imported file that is silent or undecodable will fail a
	// provider a minute from now, and saying so here is cheaper and clearer.
	key := "imports/" + uuid.New().String() + ext
	inspector := audio.NewInspector(io.LimitReader(file, maxImportBytes))
	if err := a.Storage.Put(r.Context(), key, inspector, header.Size, contentTypeFor(ext)); err != nil {
		a.Log.Error("store import", "key", key, "err", err)
		writeErr(w, http.StatusInternalServerError, "could not store that file")
		return
	}

	report := inspector.Report()
	if report.Bytes == 0 {
		_ = a.Storage.Delete(r.Context(), key)
		writeErr(w, http.StatusBadRequest, "that file is empty")
		return
	}

	meta := map[string]any{
		"provider": "import",
		"filename": header.Filename,
		"bytes":    report.Bytes,
		"format":   report.Format,
	}
	if report.Analysed {
		meta["measured"] = map[string]any{
			"peak":        report.Peak,
			"durationSec": report.DurationSec,
			"sampleRate":  report.SampleRate,
			"channels":    report.Channels,
		}
	}

	// A name is offered but not required: the filename is a better default than
	// an empty title, and it is what the user recognises.
	name := strings.TrimSpace(r.FormValue("name"))
	if name == "" {
		name = strings.TrimSuffix(filepath.Base(header.Filename), ext)
	}

	g, err := a.Store.ImportGeneration(r.Context(), store.Imported{
		Name:        name,
		AudioKey:    key,
		DurationSec: report.DurationSec,
		Meta:        meta,
	})
	if err != nil {
		// The row is what makes the object reachable, so an object with no row
		// is waste nothing can ever clean up.
		_ = a.Storage.Delete(r.Context(), key)
		a.Log.Error("record import", "err", err)
		writeErr(w, http.StatusInternalServerError, "could not record that file")
		return
	}

	writeJSON(w, http.StatusCreated, withHint(g))
}

func contentTypeFor(ext string) string {
	switch ext {
	case ".wav":
		return "audio/wav"
	case ".mp3":
		return "audio/mpeg"
	case ".flac":
		return "audio/flac"
	case ".ogg", ".opus":
		return "audio/ogg"
	case ".m4a", ".aac":
		return "audio/mp4"
	}
	return "application/octet-stream"
}

func formatBytes(n int64) string {
	const unit = 1 << 20
	if n < unit {
		return fmt.Sprintf("%d bytes", n)
	}
	return fmt.Sprintf("%d MB", n/unit)
}
