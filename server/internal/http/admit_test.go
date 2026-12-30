package http

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"math/rand/v2"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"runtime"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/google/uuid"

	"github.com/KevinPanchal2444/taskpro/server/internal/access"
	"github.com/KevinPanchal2444/taskpro/server/internal/identity"
)

type note struct {
	ID   uuid.UUID `path:"id"`
	Page int       `query:"page" minimum:"1"`
	Body struct {
		Title string     `json:"title" minLength:"1" maxLength:"100"`
		Day   string     `json:"day,omitempty" format:"date"`
		Tags  []string   `json:"tags,omitempty" maxItems:"3"`
		Count int        `json:"count,omitempty"`
		About *uuid.UUID `json:"about,omitempty"`
	}
}

const (
	aNote   = "/api/v1/notes/0198f3c1-7a52-7d10-9c1e-5b1f3d7a2f10"
	goodOne = `{"title":"Paint the door"}`
)

// checked is a server with an endpoint for each kind of access. The cookie names the person: ann, or root.
func checked(work func()) (*Server, *lines) {
	log := &lines{}
	s := newServerWith(Parts{Log: slog.New(slog.NewJSONHandler(log, nil)),
		Proxies: []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8")},
		Session: func(_ context.Context, token string) (Session, error) {
			if token != "ann" && token != "root" {
				return Session{}, identity.ErrRefused
			}
			return Session{ID: uuid.Max, UserID: uuid.NewSHA1(uuid.Nil, []byte(token)), IsInstanceAdmin: token == "root"}, nil
		}})
	add := func(path string, p access.Permission) {
		account(s, "POST", path, p, func(context.Context, *note) (*struct{}, error) { work(); return nil, nil })
	}
	add("/api/v1/notes/{id}", access.Self)
	add("/api/v1/public/{id}", access.Public)
	add("/api/v1/admin/{id}", access.Instance)
	return s, log
}

// post builds a request that passes every check, and lets change spoil it.
func post(path, body string, change func(*http.Request)) *http.Request {
	r := httptest.NewRequest("POST", path, strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Cookie", cookieName+"=ann")
	if change != nil {
		change(r)
	}
	return r
}

func send(s http.Handler, r *http.Request) *httptest.ResponseRecorder {
	w := patient{httptest.NewRecorder()}
	s.ServeHTTP(w, r)
	return w.ResponseRecorder
}

// patient is a recorder that takes deadlines, as a connection does.
type patient struct{ *httptest.ResponseRecorder }

func (patient) SetReadDeadline(time.Time) error  { return nil }
func (patient) SetWriteDeadline(time.Time) error { return nil }

func header(name, value string) func(*http.Request) {
	return func(r *http.Request) { r.Header.Set(name, value) }
}

func TestChecks(t *testing.T) {
	long := `{"title":"` + strings.Repeat("a", smallBody) + `"}`
	unknownLength := func(r *http.Request) { r.ContentLength = -1 }
	for name, c := range map[string]struct {
		path, body string
		change     func(*http.Request)
		want       string // code, and the first field with its code
	}{
		"nothing wrong":               {body: goodOne, want: "204"},
		"length unknown":              {body: goodOne, change: unknownLength, want: "204"},
		"our own origin":              {body: goodOne, change: header("Origin", "https://example.com"), want: "204"},
		"foreign origin":              {body: goodOne, change: header("Origin", "https://evil.example"), want: "forbidden"},
		"foreign origin, new browser": {body: goodOne, change: header("Sec-Fetch-Site", "cross-site"), want: "forbidden"},
		"text":                        {body: goodOne, change: header("Content-Type", "text/plain"), want: "unsupported_media_type"},
		"no type":                     {body: goodOne, change: func(r *http.Request) { r.Header.Del("Content-Type") }, want: "unsupported_media_type"},
		"other letters":               {body: goodOne, change: header("Content-Type", "application/json; charset=utf-8"), want: "204"},
		"too large":                   {body: strings.Repeat(" ", maxBody+1), want: "too_large"},
		"too large, length unknown":   {body: strings.Repeat(" ", maxBody+1), change: unknownLength, want: "too_large"},
		"too large, not signed in":    {body: strings.Repeat(" ", maxBody+1), change: header("Cookie", ""), want: "too_large"},
		"large, from anybody":         {path: "/api/v1/public/" + uuid.Nil.String(), body: long, want: "too_large"},
		"unknown length from anybody": {path: "/api/v1/public/" + uuid.Nil.String(), body: goodOne, change: unknownLength, want: "too_large"},
		"anybody":                     {path: "/api/v1/public/" + uuid.Nil.String(), body: goodOne, change: func(r *http.Request) { r.Header.Del("Cookie") }, want: "204"},
		"no cookie":                   {body: goodOne, change: func(r *http.Request) { r.Header.Del("Cookie") }, want: "not_signed_in"},
		"dead session":                {body: goodOne, change: header("Cookie", cookieName+"=bob"), want: "not_signed_in"},
		"not an administrator":        {path: "/api/v1/admin/" + uuid.Nil.String(), body: goodOne, want: "forbidden"},
		"an administrator":            {path: "/api/v1/admin/" + uuid.Nil.String(), body: goodOne, change: header("Cookie", cookieName+"=root"), want: "204"},
		"no id":                       {path: "/api/v1/notes/7", body: goodOne, want: "not_found"},
		"no body":                     {want: "validation_failed"},
		"half a body":                 {body: `{"title":`, want: "validation_failed"},
		"field missing":               {body: `{}`, want: "validation_failed title required"},
		"field unknown":               {body: `{"title":"a","colour":"red"}`, want: "validation_failed colour unknown"},
		"field in other letters":      {body: `{"Title":"a"}`, want: "validation_failed title required"},
		"number too large":            {body: `{"title":"a","count":99999999999999999999}`, want: "validation_failed count invalid"},
		"no whole number":             {body: `{"title":"a","count":1.0}`, want: "validation_failed count invalid"},
		"no id in the body":           {body: `{"title":"a","about":"tomorrow"}`, want: "validation_failed about invalid"},
		"field twice":                 {body: `{"title":"a","title":"b"}`, want: "validation_failed"},
		"field too long":              {body: long, want: "validation_failed title invalid"},
		"wrong kind":                  {body: `{"title":7}`, want: "validation_failed title invalid"},
		"wrong form":                  {body: `{"title":"a","day":"tomorrow"}`, want: "validation_failed day invalid"},
		"query wrong":                 {path: aNote + "?page=0", body: goodOne, want: "validation_failed page invalid"},
		"query unknown":               {path: aNote + "?pgae=1", body: goodOne, want: "validation_failed pgae unknown"},
	} {
		t.Run(name, func(t *testing.T) {
			called := false
			s, log := checked(func() { called = true })
			if c.path == "" {
				c.path = aNote
			}
			a := send(s, post(c.path, c.body, c.change))
			got := fmt.Sprint(a.Code)
			if a.Code != 204 {
				var p problem
				if err := json.Unmarshal(a.Body.Bytes(), &p); err != nil || codes[p.Code].status != a.Code || p.RequestID == "" ||
					a.Header().Get("Content-Type") != "application/problem+json" {
					t.Fatalf("not one of our errors: %d %s", a.Code, a.Body)
				}
				got = string(p.Code)
				if len(p.Errors) > 0 {
					got += " " + p.Errors[0].Field + " " + p.Errors[0].Code
				}
			}
			if !strings.HasPrefix(got, c.want) || called != (c.want == "204") {
				t.Errorf("want %s, got %s, the handler ran: %v", c.want, got, called)
			}
			if strings.Contains(log.String(), `"level":"ERROR"`) || strings.Contains(a.Body.String(), "tomorrow") || strings.Contains(a.Body.String(), "99999") || strings.Contains(a.Body.String(), "Go struct") {
				t.Errorf("%s\n%s", log, a.Body)
			}
		})
	}
}

func TestHeadersOnEveryAnswer(t *testing.T) {
	s, _ := checked(func() {})
	s.mux.HandleFunc("GET /panic", func(http.ResponseWriter, *http.Request) { panic("x") })
	for _, r := range []*http.Request{post(aNote, goodOne, nil), post(aNote, "", nil), post(aNote, goodOne, header("Origin", "https://evil.example")),
		httptest.NewRequest("GET", "/healthz", nil), httptest.NewRequest("GET", "/nothing", nil), httptest.NewRequest("GET", "/panic", nil)} {
		a := send(s, r)
		for name, value := range map[string]string{"Strict-Transport-Security": "max-age=31536000", "X-Content-Type-Options": "nosniff",
			"Referrer-Policy": "same-origin", "Cross-Origin-Opener-Policy": "same-origin", "Cross-Origin-Resource-Policy": "same-origin",
			"Permissions-Policy": "camera=(), microphone=(), geolocation=()", "Cache-Control": "no-store"} {
			if a.Header().Get(name) != value {
				t.Errorf("%s: %s is %q", r.URL, name, a.Header().Get(name))
			}
		}
		if csp := a.Header().Get("Content-Security-Policy"); !strings.HasPrefix(csp, "default-src 'none'; script-src 'self'; ") || !strings.HasSuffix(csp, "; frame-ancestors 'none'") {
			t.Errorf("%s: %s", r.URL, csp)
		}
		if len(a.Header().Get("Taskpro-Request-Id")) != 36 {
			t.Errorf("%s has no request id", r.URL)
		}
	}
}

// The browser lets pages of other websites read an answer only if a header allows it.
func TestNoOtherWebsiteMayRead(t *testing.T) {
	s, _ := checked(func() {})
	for _, method := range []string{"OPTIONS", "GET", "POST"} {
		for _, path := range []string{aNote, "/healthz", "/"} {
			r := post(path, "", header("Origin", "https://evil.example"))
			r.Method = method
			r.Header.Set("Access-Control-Request-Method", "POST")
			for name := range send(s, r).Header() {
				if strings.HasPrefix(name, "Access-Control-") {
					t.Errorf("%s %s: %s", method, path, name)
				}
			}
		}
	}
}

func TestLimitPerMinute(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, _ := checked(func() {})
		public := "/api/v1/public/" + uuid.Nil.String()
		from := func(address, forwarded string) func(*http.Request) {
			return func(r *http.Request) {
				r.RemoteAddr = address
				if forwarded != "" {
					r.Header.Set("X-Forwarded-For", forwarded)
				}
			}
		}
		for name, c := range map[string]struct {
			path        string
			first, same func(*http.Request) // same counts together with first
			other       func(*http.Request) // other does not
		}{
			"a person, from anywhere": {aNote, from("192.0.2.1:1", ""), from("198.51.100.1:1", ""), header("Cookie", cookieName+"=root")},
			"an address, as IPv6":     {public, from("192.0.2.33:1", ""), from("[::ffff:192.0.2.33]:1", ""), from("192.0.2.34:1", "")},
			"a proxy that adds ports": {public, from("10.0.0.1:1", "203.0.113.50"), from("10.0.0.1:1", "203.0.113.50:4711"), from("10.0.0.1:1", "[2001:db8:7::1]")},
			"an address":              {public, from("192.0.2.1:1", ""), from("192.0.2.1:9", ""), from("192.0.2.2:1", "")},
			"a network of IPv6":       {public, from("[2001:db8::1]:1", ""), from("[2001:db8:0:ff:2::9]:1", ""), from("[2001:db8:0:100::1]:1", "")},
			"behind our proxy":        {public, from("10.0.0.1:1", "203.0.113.9"), from("10.0.0.2:1", "1.2.3.4, 203.0.113.9, 10.9.9.9"), from("10.0.0.1:1", "203.0.113.8")},
			"a proxy that lies":       {public, from("192.0.2.77:1", "203.0.113.1"), from("192.0.2.77:1", "203.0.113.2"), from("192.0.2.78:1", "203.0.113.1")},
		} {
			for i := range 600 {
				if a := send(s, post(c.path, goodOne, c.first)); a.Code != 204 {
					t.Fatalf("%s: request %d: %d", name, i+1, a.Code)
				}
			}
			time.Sleep(20 * time.Second)
			if a := send(s, post(c.path, goodOne, c.same)); a.Code != 429 || a.Header().Get("Retry-After") != "40" {
				t.Errorf("%s: one too many: %d, again after %s", name, a.Code, a.Header().Get("Retry-After"))
			}
			if a := send(s, post(c.path, goodOne, c.other)); a.Code != 204 {
				t.Errorf("%s: somebody else: %d", name, a.Code)
			}
			time.Sleep(40 * time.Second)
			if a := send(s, post(c.path, goodOne, c.same)); a.Code != 204 {
				t.Errorf("%s: a minute later: %d", name, a.Code)
			}
			time.Sleep(time.Minute)
		}
	})
}

// 1,000 at once. The surplus is refused at once, the others are answered, and signing in, which
// has places of its own, works meanwhile.
func TestTooManyAtOnce(t *testing.T) {
	const all = 1000
	release := make(chan struct{})
	s, log := checked(func() { <-release })
	session := s.Session
	s.Session = func(ctx context.Context, token string) (Session, error) {
		who, err := session(ctx, "ann")
		who.UserID = uuid.NewSHA1(uuid.Nil, []byte(token))
		return who, err
	}
	account(s, "POST", "/api/v1/auth/slow", access.Public, func(context.Context, *struct{}) (*struct{}, error) { return nil, nil })
	_, client, stop := run(t, s) // Windows would refuse so many real connections by itself
	do := func(path string, person int) int {
		r := post("http://example.com"+path, goodOne, header("Cookie", fmt.Sprintf("%s=%d", cookieName, person)))
		r.RequestURI = ""
		a, err := client.Do(r)
		if err != nil {
			t.Error(err)
			return 0
		}
		defer a.Body.Close()
		_, _ = io.Copy(io.Discard, a.Body)
		return a.StatusCode
	}
	memory := func() uint64 {
		var m runtime.MemStats
		runtime.GC()
		runtime.GC()
		runtime.ReadMemStats(&m)
		return m.HeapAlloc // what is really held; the rest is space that Go keeps for later
	}
	before, goroutines := memory(), runtime.NumGoroutine()
	var mutex sync.Mutex
	answers := map[int]int{}
	var group sync.WaitGroup
	for i := range all {
		group.Go(func() {
			status := do(aNote, i/10) // ten of each person
			mutex.Lock()
			defer mutex.Unlock()
			if answers[status]++; all-answers[204] == all && answers[503]+answers[0] == all-maxInProgress {
				if status := do("/api/v1/auth/slow", 0); status != 204 { // all places are taken now
					t.Errorf("signing in meanwhile: %d", status)
				}
				close(release)
			}
		})
	}
	group.Wait()
	if answers[204] != 256 || answers[503] != all-256 {
		t.Errorf("answers: %v", answers)
	}
	slow := 0
	for line := range strings.Lines(log.String()) {
		var e struct {
			Status   int
			Duration float64 `json:"duration_ms"`
		}
		if _ = json.Unmarshal([]byte(line), &e); e.Status == 503 && e.Duration > 50 {
			slow++
		}
	}
	if slow > all/2 { // some wait for a processor when the computer has other work, but a slow way to refuse shows in all
		t.Errorf("%d were refused only after more than 50 ms", slow)
	}
	log.mu.Lock()
	log.text = bytes.Buffer{}
	log.mu.Unlock()
	for end := time.Now().Add(10 * time.Second); runtime.NumGoroutine() > goroutines+10 && time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
	}
	if after := memory(); after > before+8<<20 || len(s.places) != 0 {
		t.Errorf("%d KB more than before, %d places still taken", (after-before)>>10, len(s.places))
	}
	if err := stop(); err != nil {
		t.Error(err)
	}
}

// One byte a second. The connection is cut, and until then only somebody who is signed in holds a place.
func TestSlowBody(t *testing.T) {
	for name, c := range map[string]struct {
		cookie string
		length int
		places int
	}{
		"small, not signed in": {"bob", 100, 0},
		"large, not signed in": {"bob", smallBody + 1, 0},
		"small":                {"ann", 100, 0},
		"large":                {"ann", smallBody + 1, 1},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				s, _ := checked(func() { t.Error("the handler ran") })
				network, _, stop := run(t, s)
				conn, err := network.dial()
				if err != nil {
					t.Fatal(err)
				}
				start := time.Now()
				go func() {
					_, err := fmt.Fprintf(conn, "POST %s HTTP/1.1\r\nHost: example.com\r\nCookie: %s=%s\r\nContent-Type: application/json\r\nContent-Length: %d\r\n\r\n", aNote, cookieName, c.cookie, c.length)
					for err == nil {
						time.Sleep(time.Second)
						_, err = conn.Write([]byte(" "))
					}
				}()
				go func() {
					time.Sleep(10 * time.Second)
					if len(s.places) != c.places {
						t.Errorf("%d places taken, not %d", len(s.places), c.places)
					}
				}()
				answer, _ := io.ReadAll(conn)
				if took := time.Since(start); took > 31*time.Second {
					t.Errorf("cut off after %v", took)
				}
				if c.cookie == "ann" && len(answer) > 0 {
					t.Errorf("an answer to half a request: %s", answer)
				}
				time.Sleep(11 * time.Second)
				if err := stop(); err != nil {
					t.Error(err)
				}
			})
		})
	}
}

// Whoever reads slowly keeps no place. The network in memory has no buffers, and the answer is larger than those of net/http.
func TestSlowReader(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, log := checked(func() {})
		type large struct{ Body string }
		account(s, "GET", "/api/v1/large", access.Public, func(context.Context, *struct{}) (*large, error) {
			return &large{strings.Repeat("a", 100_000)}, nil
		})
		network, _, stop := run(t, s)
		conn, err := network.dial()
		if err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(conn, "GET /api/v1/large HTTP/1.1\r\nHost: example.com\r\n\r\n"); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		if len(s.publicPlaces) != 0 || strings.Contains(log.String(), `"msg":"request"`) {
			t.Errorf("%d places are taken until the client has read the answer: %s", len(s.publicPlaces), log)
		}
		time.Sleep(answerTime + time.Second)
		if !strings.Contains(log.String(), `"aborted":true`) {
			t.Errorf("an answer that was cut off looks complete: %s", log)
		}
		if err := stop(); err != nil {
			t.Error(err)
		}
	})
}

// The answer to thousands of faults is not many times as large as the request.
func TestManyFaults(t *testing.T) {
	var query strings.Builder
	for i := range 5000 {
		fmt.Fprintf(&query, "&%d", i)
	}
	s, _ := checked(func() {})
	if a := send(s, post(aNote+"?"+query.String(), goodOne, nil)); a.Code != 422 || a.Body.Len() > 5000 {
		t.Errorf("%d with %d bytes", a.Code, a.Body.Len())
	}
}

// Wrong cookies are counted by network, before the database is asked. Others with the same address go on until then,
// and one right cookie costs nothing.
func TestWrongCookies(t *testing.T) {
	s, _ := checked(func() {})
	asked := 0
	session := s.Session
	s.Session = func(ctx context.Context, token string) (Session, error) { asked++; return session(ctx, token) }
	from := func(address, cookie string) int {
		return send(s, post(aNote, goodOne, func(r *http.Request) { r.RemoteAddr = address + ":1"; r.Header.Set("Cookie", cookieName+"="+cookie) })).Code
	}
	for range 100 {
		if status := from("192.0.2.1", "ann"); status != 204 {
			t.Fatalf("a right one: %d", status)
		}
	}
	for i := range 601 {
		if status := from("192.0.2.1", "wrong"); status != 401 {
			t.Fatalf("wrong one %d: %d", i+1, status)
		}
	}
	asked = 0
	if status := from("192.0.2.1", "wrong"); status != 429 || asked != 0 {
		t.Errorf("one too many: %d, asked %d times", status, asked)
	}
	if status := from("192.0.2.2", "ann"); status != 204 {
		t.Errorf("another network: %d", status)
	}
	if status := send(s, post(aNote, goodOne, header("Cookie", ""))).Code; status != 401 || asked != 1 {
		t.Errorf("without a cookie: %d, asked %d times", status, asked)
	}
}

// One person cannot take all places. A handler that panics gives its place back.
func TestPlacesOfOnePerson(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		release := make(chan struct{})
		s, _ := checked(func() { <-release; panic("x") })
		var group sync.WaitGroup
		for range 32 {
			group.Go(func() {
				if a := send(s, post(aNote, goodOne, nil)); a.Code != 500 {
					t.Error(a.Code)
				}
			})
		}
		synctest.Wait()
		if a := send(s, post(aNote, goodOne, nil)); a.Code != 503 || len(s.places) != 32 {
			t.Errorf("number 33: %d, %d places taken", a.Code, len(s.places))
		}
		close(release)
		group.Wait()
		if len(s.places) != 0 || len(s.limits.inside) != 0 {
			t.Errorf("%d places still taken, %d people still inside", len(s.places), len(s.limits.inside))
		}
	})
}

// When all places are taken, nobody has to send a body first to hear it.
func TestBusyBeforeTheBody(t *testing.T) {
	s, _ := checked(func() {})
	for range cap(s.places) {
		s.places <- struct{}{}
	}
	r := post(aNote, goodOne, nil)
	r.Body = io.NopCloser(readerFunc(func([]byte) (int, error) { t.Error("the body was read"); return 0, io.EOF }))
	if a := send(s, r); a.Code != 503 {
		t.Error(a.Code)
	}
}

type readerFunc func([]byte) (int, error)

func (f readerFunc) Read(b []byte) (int, error) { return f(b) }

func TestStrangeProxy(t *testing.T) {
	s, log := checked(func() {})
	for range 3 {
		send(s, post(aNote, goodOne, func(r *http.Request) { r.RemoteAddr = "192.0.2.7:1"; r.Header.Set("X-Forwarded-For", "203.0.113.9") }))
	}
	if n := strings.Count(log.String(), "TASKPRO_TRUSTED_PROXIES"); n != 1 || strings.Contains(log.String(), "192.0.2.7") {
		t.Errorf("%d warnings: %s", n, log)
	}
}

// Paths that the mux would answer itself get our error, and handlers see the whole session.
func TestUncleanPathsAndSession(t *testing.T) {
	s, _ := checked(func() {})
	var seen Session
	account(s, "GET", "/api/v1/session", access.Self, func(ctx context.Context, _ *struct{}) (*struct{}, error) {
		seen = answerOf(ctx).session
		return nil, nil
	})
	for _, path := range []string{"//a", "/x/../y", "/api//v1/session", "/./healthz", "//"} {
		r := httptest.NewRequest("GET", "/", nil)
		r.URL.Path = path
		if a := send(s, r); a.Code != 404 || a.Header().Get("Content-Type") != "application/problem+json" {
			t.Errorf("%s: %d %s", path, a.Code, a.Body)
		}
	}
	r := httptest.NewRequest("GET", "/api/v1/session", nil)
	r.Header.Set("Cookie", cookieName+"=root")
	if a := send(s, r); a.Code != 204 || seen != (Session{ID: uuid.Max, UserID: uuid.NewSHA1(uuid.Nil, []byte("root")), IsInstanceAdmin: true}) {
		t.Errorf("%d %+v", a.Code, seen)
	}
}

// A mistake that huma notices in the server is not the client's fault.
func TestFaultsOfHuma(t *testing.T) {
	if fault, ok := shapeFault(500, "x", nil).(Fault); ok {
		t.Errorf("%+v", fault)
	}
}

// Requests spoiled at random, always the same ones. None may look like a mistake of the server.
func TestTamperedRequests(t *testing.T) {
	random := rand.New(rand.NewPCG(1, 2))
	pick := func(from ...string) string { return from[random.IntN(len(from))] }
	deep := strings.Repeat(`{"title":`, 20000)
	refused := 0
	for i := range 400 {
		s, log := checked(func() {})
		path := pick(aNote, aNote, aNote, "/api/v1/notes/%00", "/api/v1/notes/..%2f..", "/api/v1/public/"+uuid.Nil.String()+"?page=%ff", aNote+"?page=9999999999999999999999", aNote+"?%zz")
		body := pick(goodOne, goodOne, deep, strings.Repeat("[", 100000), `{"title":"\ud800"}`, "{\"title\":\"\xff\xfe\"}", `{"title":1e999999}`, `{"tags":{"a":[null]}}`,
			`null`, `[]`, `"a"`, "\x00\x01\x02", strings.Repeat("a", maxBody+1), `{"title":null}`, `{"title":"a","tags":[1,2,3,4,5]}`, `{"title":"a"}{"title":"b"}`)
		if random.IntN(3) == 0 {
			spoiled := []byte(body)
			spoiled[random.IntN(len(spoiled))] = byte(random.IntN(256))
			body = string(spoiled)
		}
		r := post(path, body, func(r *http.Request) {
			switch random.IntN(8) {
			case 0:
				r.Header.Set("Content-Type", pick("text/html", "application/xml", ";;;", "multipart/form-data"))
			case 1:
				r.Header.Set("Origin", pick("https://evil.example", "null", "\x01"))
			case 2:
				r.Header.Set("Cookie", pick("", cookieName+"=", cookieName+"=\xff", strings.Repeat("a=b;", 5000)))
			case 3:
				r.ContentLength = -1
			case 4:
				r.Header.Set("X-Forwarded-For", pick(",,,", "::ffff:1.2.3.4%eth0", strings.Repeat("1.1.1.1,", 2000)))
			case 5:
				r.Header.Set("Accept", pick("text/html", ";q=x", "application/cbor"))
			}
		})
		if a := send(s, r); a.Code >= 400 && a.Code < 500 {
			refused++
		} else if a.Code != 204 {
			t.Errorf("request %d, %s: %d %s\n%s", i, path, a.Code, a.Body, log)
		}
	}
	if refused < 200 {
		t.Errorf("only %d were refused, so the test has lost a part", refused)
	}
}

func FuzzBody(f *testing.F) {
	f.Add(goodOne)
	f.Add(`{"title":"a","day":"2027-03-01","tags":["b"]}`)
	s, _ := checked(func() {})
	f.Fuzz(func(t *testing.T, body string) {
		if a := send(s, post(aNote, body, nil)); a.Code >= 500 {
			t.Errorf("%d %s", a.Code, a.Body)
		}
	})
}
