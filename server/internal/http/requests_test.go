package http

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus/promhttp"

	"github.com/KevinPanchal2444/taskpro/server/internal/access"
	"github.com/KevinPanchal2444/taskpro/server/internal/db"
)

func get(s *Server, address string) *httptest.ResponseRecorder {
	return getWith(context.Background(), s, address)
}

// listen starts s on an address of this computer, and gives every request the name in the settings.
func listen(s *Server) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.Host = "example.com"
		s.ServeHTTP(w, r)
	}))
}

func getWith(ctx context.Context, s *Server, address string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	s.ServeHTTP(w, httptest.NewRequestWithContext(ctx, "GET", address, nil))
	return w
}

type entry struct {
	Msg       string
	RequestID string `json:"request_id"`
	Route     string
	Status    int
	Aborted   bool
	Cause     string
	Origin    string
}

func entries(t *testing.T, log *lines) (all []entry) {
	t.Helper()
	for line := range strings.Lines(log.String()) {
		var e entry
		if err := json.Unmarshal([]byte(line), &e); err != nil {
			t.Fatalf("not JSON: %s", line)
		}
		all = append(all, e)
	}
	return all
}

func TestCodes(t *testing.T) {
	statuses := map[Code]int{
		"validation_failed": 422, "filter_invalid": 422, "idempotency_mismatch": 422, "not_signed_in": 401,
		"confirmation_required": 403, "forbidden": 403, "not_found": 404, "conflict": 409, "already_exists": 409,
		"still_in_use": 409, "last_owner": 409, "feed_expired": 410, "too_large": 413, "unsupported_media_type": 415,
		"app_too_old": 426, "too_many_requests": 429, "busy": 503, "storage_full": 507, "internal": 500,
	}
	if len(codes) != len(statuses) {
		t.Errorf("%d codes, not %d", len(codes), len(statuses))
	}
	for code, status := range statuses {
		s, log := newServer()
		s.mux.HandleFunc("GET /fault", func(w http.ResponseWriter, r *http.Request) {
			for _, name := range []string{"Content-Length", "Content-Encoding", "Etag", "Last-Modified", "Set-Cookie"} {
				w.Header().Set(name, "3")
			}
			w.Header().Set("Cache-Control", "public, immutable")
			Fail(w, r, fmt.Errorf("wrapped: %w", Fault{Code: code, RetryAfter: 1500 * time.Millisecond}))
		})
		a := get(s, "/fault")
		var p map[string]any
		if err := json.Unmarshal(a.Body.Bytes(), &p); err != nil {
			t.Fatal(err)
		}
		all := entries(t, log)
		if a.Code != status || p["status"] != float64(status) || p["code"] != string(code) || p["title"] == "" ||
			p["type"] != "https://docs.taskpro.example/errors/"+string(code) || p["request_id"] != all[len(all)-1].RequestID ||
			a.Header().Get("Content-Type") != "application/problem+json" || a.Header().Get("Cache-Control") != "no-store" ||
			strings.Contains(fmt.Sprint(a.Header()), "[3]") {
			t.Errorf("%s: %d %v %v", code, a.Code, a.Header(), p)
		}
		wait := ""
		if code == TooManyRequests || code == Busy {
			wait = "2"
		}
		if got := a.Header().Get("Retry-After"); got != wait {
			t.Errorf("%s: Retry-After %q", code, got)
		}
	}
}

func TestFieldFaults(t *testing.T) {
	s, _ := newServer()
	s.mux.HandleFunc("GET /fault", func(w http.ResponseWriter, r *http.Request) {
		Fail(w, r, Fault{Code: ValidationFailed, Fields: []FieldFault{{"due_date", "before_start", "The due date is before the start date"}}})
	})
	want := `"errors":[{"field":"due_date","code":"before_start","message":"The due date is before the start date"}]`
	if a := get(s, "/fault"); !strings.Contains(a.Body.String(), want) {
		t.Error(a.Body)
	}
}

func TestFaultsOfTheServer(t *testing.T) {
	for name, fault := range map[string]Fault{"unknown code": {Code: "MARKED"}, "internal": {Code: Internal}} {
		s, log := newServer()
		s.mux.HandleFunc("GET /fault", func(w http.ResponseWriter, r *http.Request) { Fail(w, r, fault) })
		if a := get(s, "/fault"); a.Code != 500 || strings.Contains(a.Body.String(), "MARKED") || !strings.Contains(log.String(), `"level":"ERROR"`) {
			t.Errorf("%s: %d %s %s", name, a.Code, a.Body, log)
		}
	}
	s, _ := newServer()
	s.mux.HandleFunc("GET /busy", func(w http.ResponseWriter, r *http.Request) { Fail(w, r, Fault{Code: Busy}) })
	if got := get(s, "/busy").Header().Get("Retry-After"); got != "1" {
		t.Errorf("Retry-After %q", got)
	}
}

func TestUnknownAddress(t *testing.T) {
	s, _ := newServer()
	if a := get(s, "/nowhere"); a.Code != 404 || !strings.Contains(a.Body.String(), `"code":"not_found"`) {
		t.Errorf("%d %s", a.Code, a.Body)
	}
}

func TestPanic(t *testing.T) {
	s, log := newServer()
	s.mux.HandleFunc("GET /before", func(_ http.ResponseWriter, r *http.Request) {
		_ = strings.Split(r.URL.Path, "/")[9]
	})
	s.mux.HandleFunc("GET /after", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Length", "10")
		_, _ = io.WriteString(w, "half")
		panic("later")
	})
	s.mux.HandleFunc("GET /fail-after", func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "half")
		w.(http.Flusher).Flush()
		Fail(w, r, errors.New("later"))
	})
	s.mux.HandleFunc("GET /abort", func(http.ResponseWriter, *http.Request) { panic(http.ErrAbortHandler) })
	server := listen(s)
	defer server.Close()
	server.Client().Transport.(*http.Transport).DisableKeepAlives = true // on a used connection the client tries again
	read := func(path string) (int, string, error) {
		a, err := server.Client().Get(server.URL + path)
		if err != nil {
			return 0, "", err
		}
		defer a.Body.Close()
		body, err := io.ReadAll(a.Body)
		return a.StatusCode, string(body), err
	}
	if status, body, err := read("/before"); status != 500 || !strings.Contains(body, `"code":"internal"`) || strings.Contains(body, "map") || err != nil {
		t.Errorf("before the answer: %d %s %v", status, body, err)
	}
	for _, path := range []string{"/after", "/fail-after", "/abort"} {
		if _, body, err := read(path); err == nil {
			t.Errorf("%s looks complete to the client: %q", path, body)
		}
	}
	if status, _, err := read("/healthz"); status != 200 || err != nil {
		t.Errorf("the server does not go on: %d %v", status, err)
	}
	server.Close() // waits for the last log line

	all := entries(t, log)
	want := []entry{
		{Msg: "panic", Route: "GET /before", Cause: "runtime error: index out of range [9] with length 2"},
		{Msg: "request", Route: "GET /before", Status: 500},
		{Msg: "panic", Route: "GET /after", Cause: "string"},
		{Msg: "request", Route: "GET /after", Status: 200, Aborted: true},
		{Msg: "unexpected error", Route: "GET /fail-after", Cause: "*errors.errorString"},
		{Msg: "request", Route: "GET /fail-after", Status: 200, Aborted: true},
		{Msg: "request", Route: "GET /abort", Aborted: true},
		{Msg: "request", Route: "GET /healthz", Status: 200},
	}
	if len(all) != len(want) {
		t.Fatalf("%d lines, not %d: %s", len(all), len(want), log)
	}
	for i, e := range all {
		if (e.Msg != "request") != strings.Contains(e.Origin, "requests_test.go:") {
			t.Errorf("line %d has the origin %q", i, e.Origin)
		}
		if e.RequestID == "" {
			t.Errorf("line %d has no request id", i)
		}
		e.Origin, e.RequestID = "", ""
		if e != want[i] {
			t.Errorf("line %d is %+v, not %+v", i, e, want[i])
		}
	}
	if all[0].RequestID != all[1].RequestID || all[1].RequestID == all[3].RequestID {
		t.Error("request ids do not tell the requests apart")
	}
}

func TestLogHoldsNothingFromTheRequest(t *testing.T) {
	const marked = "MARKED"
	s, log := newServer()
	s.mux.HandleFunc("/panic/{id}", func(_ http.ResponseWriter, r *http.Request) { panic("cannot open " + r.URL.String()) })
	s.mux.HandleFunc("/panic-error/{id}", func(_ http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		panic(fmt.Errorf("body %s", body))
	})
	s.mux.HandleFunc("/fail/{id}", func(w http.ResponseWriter, r *http.Request) {
		Fail(w, r, fmt.Errorf("cannot read %s: %w", r.PathValue("id"), errors.New(r.Header.Get("Authorization"))))
	})
	for _, path := range []string{"/healthz", "/panic/", "/panic-error/", "/fail/", "/nowhere/", "/../", "//"} {
		if path != "/healthz" {
			path += marked
		}
		r := httptest.NewRequest(marked, "/", strings.NewReader(marked))
		r.URL.Path, r.URL.RawQuery = path, "token="+marked
		for _, header := range []string{"X-Request-Id", "Authorization", "Cookie", "User-Agent", "Referer", "X-Forwarded-For", "Traceparent"} {
			r.Header.Set(header, marked)
		}
		w := httptest.NewRecorder()
		s.ServeHTTP(w, r)
		if strings.Contains(w.Body.String(), marked) && w.Code != http.StatusTemporaryRedirect {
			t.Errorf("%s: the answer repeats the request: %s", path, w.Body)
		}
	}
	if n := strings.Count(log.String(), `"msg":"request"`); n != 7 {
		t.Errorf("%d lines for 7 requests", n)
	}
	if strings.Contains(log.String(), marked) {
		t.Errorf("the log repeats the request:\n%s", log)
	}
}

type databaseFault struct{}

func (databaseFault) Error() string    { return "Key (email)=(MARKED) already exists" }
func (databaseFault) SQLState() string { return "23505" }

func TestCauseNamesTheDatabaseFault(t *testing.T) {
	if got := cause(fmt.Errorf("MARKED: %w", databaseFault{})); got != "*fmt.wrapError: http.databaseFault 23505" {
		t.Error(got)
	}
	if got := cause(fmt.Errorf("MARKED %w: %w", db.ErrBusy, databaseFault{})); got != "*fmt.wrapErrors: *errors.errorString, http.databaseFault 23505" {
		t.Error(got)
	}
}

func TestStatusInTheLog(t *testing.T) {
	for name, test := range map[string]struct {
		handler http.HandlerFunc
		status  int
	}{
		"nothing written": {func(http.ResponseWriter, *http.Request) {}, 200},
		"only written":    {func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "x") }, 200},
		"only flushed":    {func(w http.ResponseWriter, _ *http.Request) { w.(http.Flusher).Flush(); w.WriteHeader(500) }, 200},
		"hint first":      {func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(103); w.WriteHeader(404) }, 404},
		"written twice":   {func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(204); w.WriteHeader(500) }, 204},
		"wrong status":    {func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(1) }, 500},
	} {
		s, log := newServer()
		s.mux.HandleFunc("GET /x", test.handler)
		server := listen(s)
		a, err := server.Client().Get(server.URL + "/x")
		if err != nil {
			t.Fatal(err)
		}
		a.Body.Close()
		server.Close()
		all := entries(t, log)
		if last := all[len(all)-1]; last.Status != test.status || a.StatusCode != test.status {
			t.Errorf("%s: %d in the log, %d sent, not %d", name, last.Status, a.StatusCode, test.status)
		}
	}
}

func TestResponseController(t *testing.T) {
	s, _ := newServer()
	s.mux.HandleFunc("GET /x", func(w http.ResponseWriter, _ *http.Request) {
		c := http.NewResponseController(w)
		if err := errors.Join(c.SetReadDeadline(time.Time{}), c.SetWriteDeadline(time.Time{}), c.Flush()); err != nil {
			t.Error(err)
		}
	})
	server := listen(s)
	defer server.Close()
	if a, err := server.Client().Get(server.URL + "/x"); err != nil || a.StatusCode != 200 {
		t.Error(a, err)
	}
}

// measured is what Prometheus gets.
func measured() string {
	w := httptest.NewRecorder()
	promhttp.Handler().ServeHTTP(w, httptest.NewRequest("GET", "/metrics", nil))
	return w.Body.String()
}

func TestMeasurements(t *testing.T) {
	s, _ := newServer(Check{Name: "broken", Run: func(context.Context) error { return errors.New("broken") }})
	s.handle("GET /measured/{id}", func(w http.ResponseWriter, r *http.Request) {
		switch r.PathValue("id") {
		case "busy":
			Fail(w, r, Fault{Code: Busy})
		case "gone":
			panic(http.ErrAbortHandler)
		case "stream":
			w.Header().Set("Content-Type", "text/event-stream")
		}
	}, access.Public)
	s.mux.HandleFunc("GET /undeclared", func(http.ResponseWriter, *http.Request) {})
	numbers := regexp.MustCompile(`(?m)^(taskpro_http_requests_total\{.*|taskpro_requests_refused_total\{.*|taskpro_http_request_seconds_count) (\d+)$`)
	count := func() map[string]int {
		counts := map[string]int{}
		for _, line := range numbers.FindAllStringSubmatch(measured(), -1) {
			counts[line[1]], _ = strconv.Atoi(line[2])
		}
		return counts
	}
	before := count()
	for _, path := range []string{"/measured/MARKED@example.com", "/measured/MARKED", "/measured/busy", "/measured/stream", "/undeclared", "//MARKED", "/MARKED/x", "/readyz"} {
		get(s, path)
	}
	func() {
		defer func() { _ = recover() }()
		get(s, "/measured/gone")
	}()
	s.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("MARKED", "/measured/1", nil))
	after := count()
	for name, n := range before {
		if after[name] -= n; after[name] == 0 {
			delete(after, name)
		}
	}
	route := func(route, status string) string {
		return fmt.Sprintf(`taskpro_http_requests_total{route=%q,status=%q}`, route, status)
	}
	want := map[string]int{
		route("GET /measured/{id}", "200"): 3, route("GET /measured/{id}", "503"): 1, route("GET /measured/{id}", "none"): 1,
		route("GET /readyz", "503"): 1, route("other", "200"): 1, route("other", "404"): 1, route("/", "404"): 2,
		`taskpro_requests_refused_total{reason="busy"}`: 1, "taskpro_http_request_seconds_count": 9, // all but the stream
	}
	if !maps.Equal(after, want) {
		t.Errorf("got  %v\nwant %v", after, want)
	}
	if text := measured(); strings.Contains(text, "MARKED") || !strings.Contains(text, `reason="too_many_requests"`) {
		t.Error("something that was typed is a label, or a reason is missing")
	}
}

func TestOnlyOurName(t *testing.T) {
	s, log := newServer()
	for _, c := range []struct {
		host, path string
		status     int
	}{
		{"example.com", "/readyz", 200},
		{"example.com:18443", "/readyz", 200}, // a container or a proxy with another port
		{"EXAMPLE.com.", "/readyz", 200},
		{"attacker.test", "/", 421},
		{"attacker.test", "/readyz", 421},
		{"attacker.test", "/api/v1/me", 421},
		{"attacker.test", "/healthz/", 421},
		{"attacker.test", "//healthz", 421},
		{"example.com.attacker.test", "/readyz", 421},
		{"example.com@attacker.test", "/readyz", 421},
		{"sub.example.com", "/readyz", 421},
		{"127.0.0.1:8080", "/readyz", 421},
		{"", "/readyz", 421},
		{"127.0.0.1:8080", "/healthz", 200}, // inside the container
	} {
		r := httptest.NewRequest("GET", "/", nil)
		r.Host, r.URL.Path = c.host, c.path
		r.Header.Set("X-Forwarded-Host", "example.com")
		if a := send(s, r); a.Code != c.status || a.Code == 421 && a.Body.Len() != 0 {
			t.Errorf("%q %s: %d %s", c.host, c.path, a.Code, a.Body)
		}
	}
	if strings.Contains(log.String(), "attacker") {
		t.Errorf("the log contains what a client has sent: %s", log)
	}
	local, err := New(Parts{Log: s.Log, URL: "http://localhost:8080"})
	if err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest("GET", "/readyz", nil)
	if r.Host = "localhost:5173"; send(local, r).Code != 200 {
		t.Error("localhost is refused")
	}
}
