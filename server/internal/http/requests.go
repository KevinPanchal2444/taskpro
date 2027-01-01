package http

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"path"
	"runtime"
	"strconv"
	"strings"
	"time"
	"uuid"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"

	"github.com/KevinPanchal2444/taskpro/server/internal/identity"
)

var (
	requestsTotal = promauto.NewCounterVec(prometheus.CounterOpts{Name: "taskpro_http_requests_total",
		Help: "Requests by route pattern and status. \"/\" is the web app; the status \"none\" means that the client was gone before the answer."}, []string{"route", "status"})
	requestSeconds = promauto.NewHistogram(prometheus.HistogramOpts{Name: "taskpro_http_request_seconds",
		Help: "How long requests take, without live connections."}) // the standard limits contain the second of the alarm
	requestsRefused = promauto.NewCounterVec(prometheus.CounterOpts{Name: "taskpro_requests_refused_total",
		Help: "Requests refused with the code too_many_requests (somebody's limit) or busy (the server has too much to do)."}, []string{"reason"})
)

func init() {
	for _, reason := range []Code{TooManyRequests, Busy} {
		requestsRefused.WithLabelValues(string(reason)) // an alarm sees the first one only if there was a 0 before it
	}
}

// headers go with every answer. Pages of the web app replace the policy with one that has a random value for styles.
var headers = map[string]string{
	"Content-Security-Policy": "default-src 'none'; script-src 'self'; style-src 'self'; img-src 'self' blob: data:; font-src 'self'; " +
		"connect-src 'self'; manifest-src 'self'; form-action 'self'; base-uri 'none'; frame-ancestors 'none'",
	"Strict-Transport-Security":    "max-age=31536000",
	"X-Content-Type-Options":       "nosniff",
	"Referrer-Policy":              "same-origin",
	"Cross-Origin-Opener-Policy":   "same-origin",
	"Cross-Origin-Resource-Policy": "same-origin",
	"Permissions-Policy":           "camera=(), microphone=(), geolocation=()",
	"Cache-Control":                "no-store",
}

type answerKey struct{}

// answer notes what a handler sends, for the log line of the request.
type answer struct {
	http.ResponseWriter
	log     *slog.Logger
	r       *http.Request
	id      string
	status  int // 0: nothing sent yet
	session Session
	token   identity.Token // empty for somebody in a browser
}

func answerOf(ctx context.Context) *answer { return ctx.Value(answerKey{}).(*answer) }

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
	a := &answer{ResponseWriter: w, log: s.Log, id: uuid.NewV7().String()}
	r = r.WithContext(context.WithValue(r.Context(), answerKey{}, a))
	a.r = r
	for name, value := range headers {
		w.Header().Set(name, value)
	}
	w.Header().Set("Taskpro-Request-Id", a.id)
	defer func() {
		thrown := recover()
		if thrown != nil && thrown != http.ErrAbortHandler {
			s.Log.Error("panic", "request_id", a.id, "route", r.Pattern, "cause", cause(thrown), "origin", origin())
			if a.status == 0 {
				newProblem(Fault{Code: Internal}, a.id).write(a)
				thrown = nil
			}
		}
		if thrown == nil {
			a.begin() // net/http sends 200 for a handler that wrote nothing
		}
		// The pattern and never the path, method or query: they can contain ids and mailed links.
		s.Log.Info("request", "request_id", a.id, "route", r.Pattern, "status", a.status,
			"duration_ms", float64(time.Since(start).Microseconds())/1000, "aborted", thrown != nil)
		s.measure(a, r, time.Since(start))
		if thrown != nil {
			panic(http.ErrAbortHandler) // net/http cuts the connection and logs nothing
		}
	}()
	// The health check inside the container knows only the address of the machine.
	if r.URL.Path != "/healthz" && nameIn(r.Host) != s.name {
		a.WriteHeader(http.StatusMisdirectedRequest)
		return
	}
	if at := r.URL.EscapedPath(); r.Method == http.MethodConnect || !strings.HasPrefix(at, "/") || strings.Contains(at, "//") || at != "/" && strings.TrimSuffix(at, "/") != path.Clean(at) {
		// For CONNECT the mux takes the path as the pattern, and the path does not belong in the log. A path like
		// /a//b or * it would answer itself, in another form than all our errors.
		Fail(a, r, Fault{Code: NotFound})
		return
	}
	if s.origins.Check(r) != nil {
		Fail(a, r, Fault{Code: Forbidden})
		return
	}
	s.mux.ServeHTTP(a, r)
}

// nameIn takes the name out of a host. The port does not count, because proxies and containers change it.
func nameIn(host string) string {
	address := url.URL{Host: host}
	return strings.ToLower(strings.TrimSuffix(address.Hostname(), "."))
}

func (s *Server) measure(a *answer, r *http.Request, took time.Duration) {
	route, status := r.Pattern, strconv.Itoa(a.status)
	// The mux can put a path in the place of the pattern, and that is what somebody typed.
	if _, declared := s.endpoints[route]; !declared && route != "/" {
		route = "other"
	}
	if a.status == 0 {
		status = "none"
	}
	requestsTotal.WithLabelValues(route, status).Inc()
	if a.Header().Get("Content-Type") != "text/event-stream" {
		requestSeconds.Observe(took.Seconds())
	}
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
