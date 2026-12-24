package http

import (
	"bytes"
	"crypto/rand"
	"io"
	"io/fs"
	"net/http"
	"strings"
	"time"
)

// webApp answers everything that is not an endpoint: with a file of the web app or, because its pages have addresses
// of their own, with index.html.
func webApp(files fs.FS) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		first, _, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, "/"), "/")
		if r.Method != http.MethodGet && r.Method != http.MethodHead || first == "api" || first == ".well-known" {
			Fail(w, r, Fault{Code: NotFound})
			return
		}
		name, keep := strings.TrimPrefix(r.URL.Path, "/"), "no-store"
		info, err := fs.Stat(files, name)
		found := err == nil && !info.IsDir()
		switch {
		case first == "assets" && !found:
			// A page from before an update asks for a script that is gone. It must not get a page in its place.
			Fail(w, r, Fault{Code: NotFound})
			return
		case first == "assets":
			keep = "public, max-age=31536000, immutable" // Vite writes a hash into the name of every file there
		case !found:
			name = "index.html"
		}
		if name == "index.html" {
			indexPage(w, r, files)
			return
		}
		file, err := files.Open(name)
		if err != nil {
			Fail(w, r, err)
			return
		}
		defer file.Close()
		w.Header().Set("Cache-Control", keep)
		if strings.HasSuffix(name, ".svg") {
			w.Header().Set("Content-Type", "image/svg+xml; charset=utf-8") // Go names no character set here
		}
		http.ServeContent(w, r, name, time.Time{}, file.(io.ReadSeeker)) // files of embed and os can do this
	}
}

// indexPage sends index.html with a new random value for the styles that dialogs create, in the policy and in the page.
// http.ServeContent could answer a condition with "not modified", and an old value would be used again.
func indexPage(w http.ResponseWriter, r *http.Request, files fs.FS) {
	html, err := fs.ReadFile(files, "index.html")
	if err != nil { // a program that was built without the web app
		Fail(w, r, Fault{Code: NotFound})
		return
	}
	nonce := rand.Text()
	w.Header().Set("Content-Security-Policy", strings.Replace(headers["Content-Security-Policy"], "style-src 'self'", "style-src 'self' 'nonce-"+nonce+"'", 1))
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write(bytes.Replace(html, []byte(`nonce=""`), []byte(`nonce="`+nonce+`"`), 1)) // fails only when the client is gone
}
