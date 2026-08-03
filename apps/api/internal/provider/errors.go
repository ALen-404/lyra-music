package provider

import (
	"errors"
	"net/http"
	"strings"
)

// APIError is a provider's own failure, kept intact. The raw upstream text is
// never replaced — our users can read it, and a tool that swallows diagnostics
// in favour of "Generation failed. Please try again." is the thing we are
// trying not to be.
type APIError struct {
	Provider string
	Status   int
	// Code is the provider's own error code when it publishes one.
	Code string
	// Raw is the upstream response body, verbatim and untruncated.
	Raw string
	// Phase says where in the run it died, so a bug report starts halfway done.
	Phase string
}

func (e *APIError) Error() string {
	var b strings.Builder
	b.WriteString(e.Provider)
	if e.Phase != "" {
		b.WriteString(" (" + e.Phase + ")")
	}
	if e.Status != 0 {
		b.WriteString(" " + http.StatusText(e.Status))
	}
	if e.Code != "" {
		b.WriteString(" [" + e.Code + "]")
	}
	if e.Raw != "" {
		b.WriteString(": " + e.Raw)
	}
	return b.String()
}

// Hint turns an error into one sentence about what happened and one about what
// to do. It is derived on read rather than stored, so improving this map
// improves generations that already failed.
//
// The default matters as much as the table: Replicate's own documentation calls
// its error taxonomy incomplete, so an unmatched code has to produce something
// useful rather than an empty string.
func Hint(err error) string {
	if err == nil {
		return ""
	}
	if errors.Is(err, ErrNotConfigured) {
		return "This provider has no API key. Add one and restart, or pick the offline model."
	}

	var apiErr *APIError
	if errors.As(err, &apiErr) {
		if h := hintForCode(apiErr.Code); h != "" {
			return h
		}
		if h := hintForStatus(apiErr.Status); h != "" {
			return h
		}
	}
	return hintForText(err.Error())
}

// HintForMessage derives a hint from an error that only survives as text,
// which is the case for anything read back out of the database.
func HintForMessage(msg string) string {
	if msg == "" {
		return ""
	}
	if strings.Contains(msg, "provider is not configured") {
		return "This provider has no API key. Add one and restart, or pick the offline model."
	}
	// Lyra's own audio assertions. These are not the provider's words, so the
	// generic "we kept the upstream message" fallback would be a lie.
	if h := hintForAudioProblem(msg); h != "" {
		return h
	}
	// Lyra's own storage, not the provider's. Falling through to "we kept the
	// provider's exact message" would blame them for the server's full disk.
	if h := hintForStorage(msg); h != "" {
		return h
	}
	if code := codeInText(msg); code != "" {
		if h := hintForCode(code); h != "" {
			return h
		}
	}
	if status := statusInText(msg); status != 0 {
		if h := hintForStatus(status); h != "" {
			return h
		}
	}
	return hintForText(msg)
}

// hintForStorage covers failures writing the finished audio, which are the
// server's own and are almost always the disk.
func hintForStorage(msg string) string {
	switch {
	case strings.Contains(msg, "no space left on device"):
		return "The server's disk is full, so the audio could not be saved. " +
			"Free some space or prune unkept takes; the model was called and " +
			"billed before this happened."
	case strings.Contains(msg, "could not store the audio"):
		return "The audio was generated but could not be saved. This is the " +
			"server's storage, not the provider — check the disk or the S3 " +
			"credentials."
	}
	return ""
}

// hintForAudioProblem covers the assertions Lyra makes about output itself,
// which are worded by audio.Problem rather than by any provider.
func hintForAudioProblem(msg string) string {
	switch {
	case strings.Contains(msg, "the audio is silent"):
		return "The model returned a file with no sound in it. Lyra already rolled " +
			"again with a new seed and got the same result — try a different model, " +
			"or a simpler prompt."
	case strings.Contains(msg, "much shorter than requested"):
		return "The model produced far less audio than asked for, which usually means " +
			"it hit its own duration ceiling. Ask for a shorter take."
	case strings.Contains(msg, "returned an empty file"):
		return "The provider reported success but sent nothing. That is a fault on " +
			"their side; roll again, and report it upstream if it repeats."
	case strings.Contains(msg, "contains invalid samples"):
		return "The audio contains invalid samples — a generation that failed inside " +
			"the model but was written out anyway. Roll again."
	case strings.Contains(msg, "too small to be audio"):
		return "The file is too small to contain audio. Roll again; if it repeats, the " +
			"model's output format may have changed upstream."
	case strings.Contains(msg, "contains no samples"):
		return "The file has an audio header but no audio in it. Roll again."
	}
	return ""
}

// codeInText finds a provider error code mentioned anywhere in a message.
func codeInText(msg string) string {
	for _, code := range []string{"E1001", "E6716", "E8367", "E8765"} {
		if strings.Contains(msg, code) {
			return code
		}
	}
	return ""
}

// statusInText recovers an HTTP status from the rendered form of APIError,
// which writes the status text rather than the number.
func statusInText(msg string) int {
	for _, status := range []int{
		http.StatusUnauthorized, http.StatusForbidden, http.StatusPaymentRequired,
		http.StatusTooManyRequests, http.StatusNotFound, http.StatusRequestTimeout,
		http.StatusGatewayTimeout, http.StatusBadGateway, http.StatusServiceUnavailable,
		http.StatusUnprocessableEntity, http.StatusBadRequest,
	} {
		if strings.Contains(msg, http.StatusText(status)) {
			return status
		}
	}
	return 0
}

func hintForStatus(status int) string {
	switch status {
	case http.StatusUnauthorized, http.StatusForbidden:
		return "The provider rejected your API key. Check it has not been revoked or rotated."
	case http.StatusPaymentRequired:
		return "The provider says the account is out of credit. Top it up and roll again."
	case http.StatusTooManyRequests:
		return "You hit the provider's rate limit. Wait a moment, then roll again."
	case http.StatusNotFound:
		return "The model was not found. Its slug may have moved — re-pin it with LYRA_REPLICATE_MODELS."
	case http.StatusRequestTimeout, http.StatusGatewayTimeout:
		return "The provider timed out. This usually clears on its own; roll again."
	case http.StatusBadGateway, http.StatusServiceUnavailable:
		return "The provider is having an outage. Nothing to fix here — try again later."
	case http.StatusUnprocessableEntity, http.StatusBadRequest:
		return "The provider rejected the request. The model's input schema may have changed upstream."
	}
	if status >= 500 {
		return "The provider failed on its side. Roll again; if it persists, it is an outage."
	}
	return ""
}

// hintForCode covers the provider-specific codes worth naming. Replicate
// publishes these; anything absent falls through to the status.
func hintForCode(code string) string {
	switch strings.ToUpper(code) {
	case "E1001":
		return "The model ran out of GPU memory. Ask for a shorter take, or use a smaller model."
	case "E6716", "E8367":
		return "The model timed out while running. Try a shorter duration."
	case "E8765":
		return "The model failed its own health check on the provider's side. Try again shortly."
	}
	return ""
}

// hintForText is the last resort: no status, no code, just an error string.
// Network failures land here, and they are the most common local cause.
func hintForText(msg string) string {
	lower := strings.ToLower(msg)
	switch {
	case strings.Contains(lower, "no such host"),
		strings.Contains(lower, "dial tcp"),
		strings.Contains(lower, "connection refused"):
		return "Lyra could not reach the provider. Check this machine's network and any proxy."
	case strings.Contains(lower, "context deadline exceeded"),
		strings.Contains(lower, "timeout"):
		return "The request timed out before the provider answered. Roll again."
	case strings.Contains(lower, "certificate"):
		return "TLS verification failed reaching the provider — usually a proxy intercepting HTTPS."
	}
	return "Lyra kept the provider's exact message above. If it is not clear, it is worth an issue."
}
