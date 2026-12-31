package http

import (
	"bytes"
	"compress/gzip"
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
	packed := pack(files)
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
		if small := packed[name]; small != nil {
			w.Header().Set("Vary", "Accept-Encoding")
			if strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") {
				w.Header().Set("Content-Encoding", "gzip")
				if strings.HasSuffix(name, ".svg") {
					w.Header().Set("Content-Type", svg)
				}
				w.Header().Set("Cache-Control", keep)
				http.ServeContent(w, r, name, time.Time{}, bytes.NewReader(small))
				return
			}
		}
		file, err := files.Open(name)
		if err != nil {
			Fail(w, r, err)
			return
		}
		defer file.Close()
		w.Header().Set("Cache-Control", keep)
		if strings.HasSuffix(name, ".svg") {
			w.Header().Set("Content-Type", svg)
		}
		if strings.HasSuffix(name, ".webmanifest") { // Go does not know it
			w.Header().Set("Content-Type", "application/manifest+json")
		}
		http.ServeContent(w, r, name, time.Time{}, file.(io.ReadSeeker)) // files of embed and os can do this
	}
}

const svg = "image/svg+xml; charset=utf-8" // Go names no character set for it

// pack compresses the scripts, styles and symbols once, when the server starts. The typeface is compressed already.
func pack(files fs.FS) map[string][]byte {
	packed := map[string][]byte{}
	for _, pattern := range []string{"assets/*.js", "assets/*.css", "symbols.svg"} {
		names, _ := fs.Glob(files, pattern) // fails only for a wrong pattern
		for _, name := range names {
			content, err := fs.ReadFile(files, name)
			if err != nil {
				continue // it is sent as it is, or the request says what is wrong
			}
			var small bytes.Buffer
			to, _ := gzip.NewWriterLevel(&small, gzip.BestCompression) // fails only for a wrong level
			_, _ = to.Write(content)                                   // memory takes everything
			_ = to.Close()
			packed[name] = small.Bytes()
		}
	}
	return packed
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
	// Every page of a workspace asks first who this is, and the browser may ask while it still reads the scripts. Not on
	// other pages: there the answer could lie unused until somebody has signed in, and would then be an old one.
	if len(r.URL.Path) > 3 && strings.HasPrefix(r.URL.Path, "/w/") {
		w.Header().Set("Link", "</api/v1/me>; rel=preload; as=fetch; crossorigin")
	}
	_, _ = w.Write(bytes.Replace(html, []byte(`nonce=""`), []byte(`nonce="`+nonce+`"`), 1)) // fails only when the client is gone
}
