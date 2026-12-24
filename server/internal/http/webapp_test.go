package http

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
)

func TestWebApp(t *testing.T) {
	files := fstest.MapFS{
		"index.html":            {Data: []byte("page")},
		"sign.svg":              {Data: []byte("<svg/>")},
		"assets/main-Ab12_-.js": {Data: []byte("script")},
	}
	const forEver, never = "public, max-age=31536000, immutable", "no-store"
	for request, want := range map[string]struct {
		status           int
		body, kept, kind string
	}{
		"GET /":                         {200, "page", never, "text/html"},
		"GET /index.html":               {200, "page", never, "text/html"},
		"GET /p/WEB-12?view=board":      {200, "page", never, "text/html"},
		"HEAD /p/WEB-12":                {200, "", never, "text/html"},
		"GET /apiary":                   {200, "page", never, "text/html"},
		"GET /sign.svg":                 {200, "<svg/>", never, "image/svg+xml"},
		"GET /assets/main-Ab12_-.js":    {200, "script", forEver, "text/javascript"},
		"GET /assets/main-old.js":       {404, "not_found", never, "application/problem+json"},
		"GET /assets":                   {404, "not_found", never, "application/problem+json"},
		"GET /assets/":                  {404, "not_found", never, "application/problem+json"},
		"GET /api":                      {404, "not_found", never, "application/problem+json"},
		"GET /api/v1/unknown":           {404, "not_found", never, "application/problem+json"},
		"GET /.well-known/security.txt": {404, "not_found", never, "application/problem+json"},
		"GET /healthz":                  {200, "ok", never, "text/plain"},
		"POST /":                        {404, "not_found", never, "application/problem+json"},
		"DELETE /assets/main-Ab12_-.js": {404, "not_found", never, "application/problem+json"},
	} {
		s, _ := newServer()
		s.mux = http.NewServeMux() // the real one answers "/" with the files in the program
		s.mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("ok")) })
		s.mux.HandleFunc("/", webApp(files))
		method, address, _ := strings.Cut(request, " ")
		a := httptest.NewRecorder()
		s.ServeHTTP(a, httptest.NewRequest(method, address, nil))
		if a.Code != want.status || !strings.Contains(a.Body.String(), want.body) || a.Header().Get("Cache-Control") != want.kept ||
			!strings.HasPrefix(a.Header().Get("Content-Type"), want.kind) {
			t.Errorf("%s: %d %v %s", request, a.Code, a.Header(), a.Body)
		}
	}

	s, _ := newServer()
	s.mux = http.NewServeMux()
	s.mux.HandleFunc("/", webApp(fstest.MapFS{}))
	if a := get(s, "/"); a.Code != 404 {
		t.Errorf("a program without the web app: %d", a.Code)
	}
}
