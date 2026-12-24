package http

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"runtime"
	"strings"
	"time"
	"uuid"
)

type answerKey struct{}

// answer notes what a handler sends, for the log line of the request.
type answer struct {
	http.ResponseWriter
	log    *slog.Logger
	id     string
	status int // 0: nothing sent yet
}

func (a *answer) WriteHeader(status int) {
	a.ResponseWriter.WriteHeader(status)
	// 1xx only announces the answer; after 101 the connection belongs to somebody else.
	if a.status == 0 && (status >= 200 || status == http.StatusSwitchingProtocols) {
		a.status = status
	}
}

func (a *answer) Write(b []byte) (int, error) {
	a.begin()
	return a.ResponseWriter.Write(b)
}

func (a *answer) Flush() { _ = a.FlushError() }

func (a *answer) FlushError() error {
	a.begin()
	return http.NewResponseController(a.ResponseWriter).Flush()
}

// Unwrap lets http.ResponseController reach the connection.
func (a *answer) Unwrap() http.ResponseWriter { return a.ResponseWriter }

func (a *answer) begin() {
	if a.status == 0 {
		a.status = http.StatusOK
	}
}

// ServeHTTP gives every request an id, a log line, and an answer even if the handler panics.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	start := time.Now()
	// An id sent by the client is ignored: it could be anything, also another request's id.
	a := &answer{ResponseWriter: w, log: s.log, id: uuid.NewV7().String()}
	r = r.WithContext(context.WithValue(r.Context(), answerKey{}, a))
	defer func() {
		thrown := recover()
		if thrown != nil && thrown != http.ErrAbortHandler {
			s.log.Error("panic", "request_id", a.id, "route", r.Pattern, "cause", cause(thrown), "origin", origin())
			if a.status == 0 {
				writeFault(a, a.id, Fault{Code: Internal})
				thrown = nil
			}
		}
		if thrown == nil {
			a.begin() // net/http sends 200 for a handler that wrote nothing
		}
		// The pattern and never the path, method or query: they can contain ids and mailed links.
		s.log.Info("request", "request_id", a.id, "route", r.Pattern, "status", a.status,
			"duration_ms", float64(time.Since(start).Microseconds())/1000, "aborted", thrown != nil)
		if thrown != nil {
			panic(http.ErrAbortHandler) // net/http cuts the connection and logs nothing
		}
	}()
	if r.Method == http.MethodConnect {
		// For this method the mux takes the path as the pattern, and the path does not belong in the log.
		Fail(a, r, Fault{Code: NotFound})
		return
	}
	s.mux.ServeHTTP(a, r)
}

// origin lists the places that led to a panic, the nearest first. Unlike debug.Stack it shows no arguments.
func origin() string {
	callers := make([]uintptr, 32)
	frames := runtime.CallersFrames(callers[:runtime.Callers(3, callers)])
	var places []string
	for {
		frame, more := frames.Next()
		places = append(places, fmt.Sprintf("%s %s:%d", frame.Function, frame.File, frame.Line))
		if !more {
			return strings.Join(places, "\n")
		}
	}
}
