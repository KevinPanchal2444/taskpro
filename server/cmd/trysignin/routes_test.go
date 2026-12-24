package main

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/google/uuid"
)

// The browser is sent only to an app on this device, also when the person refuses.
func TestCancelLeadsOnlyToTheApp(t *testing.T) {
	for address, want := range map[string]string{
		"taskpro://auth":           "taskpro://auth?error=access_denied&state=s",
		"https://evil.example/":    "",
		"http://127.0.0.1.evil/":   "",
		"http://localhost:50000/":  "",
		"taskpro://auth.evil/path": "",
	} {
		form := url.Values{"redirect_uri": {address}, "code_challenge": {strings.Repeat("a", 43)}, "state": {"s"}, "answer": {"cancel"}}
		r := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/auth/app/authorize", strings.NewReader(form.Encode()))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		w := httptest.NewRecorder()
		routes(nil, uuid.Nil).ServeHTTP(w, r)
		if got := w.Header().Get("Location"); got != want {
			t.Errorf("%s: sent to %q, want %q", address, got, want)
		}
	}
}
