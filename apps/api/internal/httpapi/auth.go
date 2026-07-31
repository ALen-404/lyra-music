package httpapi

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"strings"
)

// sessionCookie holds a token derived from the shared password.
//
// A cookie rather than a header because <audio src> and EventSource cannot send
// an Authorization header — the browser has to be able to authenticate a plain
// GET for audio playback and the SSE stream to keep working untouched.
const sessionCookie = "lyra_session"

// deliberately no users, roles, or sessions table: for a project this size an
// account system is the largest lasting attack surface available, and the
// per-user spend cap that would justify one cannot be built against a provider
// with no spend API. Multi-user deployments belong behind a reverse proxy.
func sessionToken(password string) string {
	sum := sha256.Sum256([]byte("lyra-session-v1:" + password))
	return hex.EncodeToString(sum[:])
}

// requireAccess gates every route when a password is configured. With no
// password it is a pass-through, which is only reachable on a loopback bind or
// with an explicit override — config.checkExposure enforces that.
func (a *API) requireAccess(next http.Handler) http.Handler {
	if a.AccessPassword == "" {
		return next
	}
	want := sessionToken(a.AccessPassword)

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Logging in and asking whether login is needed must not require login.
		if r.URL.Path == "/api/session" || r.URL.Path == "/api/health" {
			next.ServeHTTP(w, r)
			return
		}
		if r.Method == http.MethodOptions {
			next.ServeHTTP(w, r)
			return
		}

		if a.authorised(r, want) {
			next.ServeHTTP(w, r)
			return
		}
		writeErr(w, http.StatusUnauthorized, "this Lyra requires a password")
	})
}

func (a *API) authorised(r *http.Request, want string) bool {
	if c, err := r.Cookie(sessionCookie); err == nil {
		if subtle.ConstantTimeCompare([]byte(c.Value), []byte(want)) == 1 {
			return true
		}
	}
	// Bearer is accepted so scripts and the CLI do not need a cookie jar.
	if raw := r.Header.Get("Authorization"); strings.HasPrefix(raw, "Bearer ") {
		given := strings.TrimPrefix(raw, "Bearer ")
		if subtle.ConstantTimeCompare([]byte(given), []byte(a.AccessPassword)) == 1 {
			return true
		}
	}
	return false
}

// session reports whether a password is required and, on POST, exchanges one
// for a cookie.
func (a *API) session(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		authed := a.AccessPassword == "" || a.authorised(r, sessionToken(a.AccessPassword))
		writeJSON(w, http.StatusOK, map[string]bool{
			"required":      a.AccessPassword != "",
			"authenticated": authed,
		})
		return
	}

	if a.AccessPassword == "" {
		writeErr(w, http.StatusBadRequest, "this Lyra has no password set")
		return
	}

	var body struct {
		Password string `json:"password"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 4<<10)).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON body")
		return
	}

	if subtle.ConstantTimeCompare([]byte(body.Password), []byte(a.AccessPassword)) != 1 {
		writeErr(w, http.StatusUnauthorized, "wrong password")
		return
	}

	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookie,
		Value:    sessionToken(a.AccessPassword),
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		// Secure is not set: a self-host on http://localhost would reject the
		// cookie. Deployments on a real domain belong behind a TLS proxy, which
		// is where the Secure flag should be added.
		MaxAge: 30 * 24 * 3600,
	})
	writeJSON(w, http.StatusOK, map[string]bool{"authenticated": true})
}
