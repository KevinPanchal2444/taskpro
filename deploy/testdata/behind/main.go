// Command behind stands behind a proxy in place of the server, whose live stream and uploads do not exist yet.
package main

import (
	"crypto/sha256"
	"fmt"
	"io"
	"log"
	"net/http"
	"time"
)

func main() {
	http.HandleFunc("GET /stream", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("X-Accel-Buffering", "no")
		for r.Context().Err() == nil {
			_, _ = fmt.Fprintln(w, ": line")
			_ = http.NewResponseController(w).Flush()
			time.Sleep(time.Second)
		}
	})
	http.HandleFunc("POST /upload", func(w http.ResponseWriter, r *http.Request) {
		sum := sha256.New()
		if _, err := io.Copy(sum, r.Body); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		h := r.Header
		_, _ = fmt.Fprintf(w, "%x %s %s %s", sum.Sum(nil), r.Host, h.Get("X-Forwarded-Proto"), h.Get("X-Forwarded-For"))
	})
	log.Fatal(http.ListenAndServe("127.0.0.1:8080", nil))
}
