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
		"GET /":                         {200, "page", never, "text/html; charset=utf-8"},
		"GET /index.html":               {200, "page", never, "text/html; charset=utf-8"},
		"GET /p/WEB-12?view=board":      {200, "page", never, "text/html; charset=utf-8"},
		"HEAD /p/WEB-12":                {200, "", never, "text/html; charset=utf-8"},
		"GET /apiary":                   {200, "page", never, "text/html; charset=utf-8"},
		"GET /sign.svg":                 {200, "<svg/>", never, "image/svg+xml; charset=utf-8"},
		"GET /assets/main-Ab12_-.js":    {200, "script", forEver, "text/javascript; charset=utf-8"},
		"GET /assets/main-old.js":       {404, "not_found", never, "application/problem+json"},
		"GET /assets":                   {404, "not_found", never, "application/problem+json"},
		"GET /assets/":                  {404, "not_found", never, "application/problem+json"},
		"GET /api":                      {404, "not_found", never, "application/problem+json"},
		"GET /api/v1/unknown":           {404, "not_found", never, "application/problem+json"},
		"GET /.well-known/security.txt": {404, "not_found", never, "application/problem+json"},
		"GET /healthz":                  {200, "ok", never, "text/plain; charset=utf-8"},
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
			a.Header().Get("Content-Type") != want.kind {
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

func TestRandomValueForStyles(t *testing.T) {
	s, _ := newServer()
	s.mux = http.NewServeMux()
	s.mux.HandleFunc("/", webApp(fstest.MapFS{"index.html": {Data: []byte(`<meta name="style-nonce" nonce="" /><script src="/a.js"></script>`)}, "sign.svg": {Data: []byte("<svg/>")}}))
	fixed := headers["Content-Security-Policy"]
	seen := map[string]bool{}
	for _, path := range []string{"/", "/", "/index.html", "/p/WEB-12"} {
		r := httptest.NewRequest("GET", path, nil)
		r.Header.Set("If-None-Match", "*") // must not lead to "not modified"
		r.Header.Set("Range", "bytes=0-3")
		a := send(s, r)
		_, rest, _ := strings.Cut(a.Header().Get("Content-Security-Policy"), "'nonce-")
		value, _, _ := strings.Cut(rest, "'")
		if len(value) < 22 || seen[value] { // 128 bits
			t.Errorf("%s: the value %q is short or was used before", path, value)
		}
		seen[value] = true
		if want := strings.Replace(fixed, "style-src 'self'", "style-src 'self' 'nonce-"+value+"'", 1); a.Header().Get("Content-Security-Policy") != want {
			t.Errorf("%s: policy %q, want %q", path, a.Header().Get("Content-Security-Policy"), want)
		}
		if want := `<meta name="style-nonce" nonce="` + value + `" /><script src="/a.js"></script>`; a.Code != 200 || a.Body.String() != want || a.Header().Get("Cache-Control") != "no-store" {
			t.Errorf("%s: %d %v %s", path, a.Code, a.Header(), a.Body)
		}
	}
	if a := get(s, "/sign.svg"); a.Header().Get("Content-Security-Policy") != fixed {
		t.Errorf("a file has the policy %q", a.Header().Get("Content-Security-Policy"))
	}
}
