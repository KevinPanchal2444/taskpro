package main

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json/v2"
	"fmt"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"
)

var encode = base64.RawURLEncoding.EncodeToString

// server is a customer's server with a key of its own.
type server struct{ key ed25519.PrivateKey }

func newServer(t *testing.T) server {
	t.Helper()
	_, key, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	return server{key}
}

func (s server) public() string { return encode(s.key.Public().(ed25519.PublicKey)) }

func (s server) request(body string, at time.Time) *http.Request {
	r := httptest.NewRequest("POST", "/v1/push", strings.NewReader(body))
	seconds := strconv.FormatInt(at.Unix(), 10)
	r.Header.Set("Taskpro-Key", s.public())
	r.Header.Set("Taskpro-Time", seconds)
	r.Header.Set("Taskpro-Signature", encode(ed25519.Sign(s.key, signedText(seconds, []byte(body)))))
	return r
}

func messages(handles ...string) string {
	var list []string
	for _, h := range handles {
		list = append(list, fmt.Sprintf(`{"handle":%q,"notification":%q}`, h, notification))
	}
	return `{"messages":[` + strings.Join(list, ",") + `]}`
}

func do(r *relay, req *http.Request) (int, string) {
	w := httptest.NewRecorder()
	r.routes().ServeHTTP(w, req)
	return w.Code, strings.TrimSpace(w.Body.String())
}

// captureLog collects the lines of the program, and brings the old target back afterwards.
func captureLog(t *testing.T) *bytes.Buffer {
	t.Helper()
	var lines bytes.Buffer
	log.SetOutput(&lines)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })
	return &lines
}

// The server shares no code with the relay. It is tested against the same file.
func TestSignatureSamples(t *testing.T) {
	file, err := os.ReadFile("../testdata/push/signatures.json")
	if err != nil {
		t.Fatal(err)
	}
	var in struct {
		Seed    string `json:"private_seed"`
		Public  string `json:"public_key"`
		Samples []struct {
			Name      string `json:"name"`
			Time      string `json:"time"`
			Body      string `json:"body"`
			Text      string `json:"signed_text"`
			Signature string `json:"signature"`
		} `json:"samples"`
	}
	if err := json.Unmarshal(file, &in); err != nil {
		t.Fatal(err)
	}
	seed, err := decode(in.Seed, ed25519.SeedSize)
	if err != nil || len(in.Samples) == 0 {
		t.Fatal(err, len(in.Samples))
	}
	s := server{ed25519.NewKeyFromSeed(seed)}
	if s.public() != in.Public {
		t.Error("the public key does not belong to the private key")
	}
	for _, sample := range in.Samples {
		text := signedText(sample.Time, []byte(sample.Body))
		if string(text) != sample.Text || encode(ed25519.Sign(s.key, text)) != sample.Signature {
			t.Errorf("%s: %q", sample.Name, text)
		}
	}
}

// None of these may reach the database: there is none here, and the relay would answer 500.
func TestRefusedPushes(t *testing.T) {
	r := &relay{now: func() time.Time { return noon }}
	s, other := newServer(t), newServer(t)
	good := messages("a")
	signed := func(change func(*http.Request)) *http.Request {
		req := s.request(good, noon)
		change(req)
		return req
	}
	sign := func(text string) string { return encode(ed25519.Sign(s.key, []byte(text))) }
	sum := sha256.Sum256([]byte(good))
	at := strconv.FormatInt(noon.Unix(), 10)
	for name, c := range map[string]struct {
		req  *http.Request
		want int
	}{
		"too old":        {s.request(good, noon.Add(-301*time.Second)), 401},
		"too early":      {s.request(good, noon.Add(301*time.Second)), 401},
		"no time":        {signed(func(q *http.Request) { q.Header.Del("Taskpro-Time") }), 401},
		"another time":   {signed(func(q *http.Request) { q.Header.Set("Taskpro-Time", strconv.FormatInt(noon.Unix()+1, 10)) }), 401},
		"no signature":   {signed(func(q *http.Request) { q.Header.Del("Taskpro-Signature") }), 401},
		"no key":         {signed(func(q *http.Request) { q.Header.Del("Taskpro-Key") }), 401},
		"short key":      {signed(func(q *http.Request) { q.Header.Set("Taskpro-Key", "AAAA") }), 401},
		"key of another": {signed(func(q *http.Request) { q.Header.Set("Taskpro-Key", other.public()) }), 401},
		"signature of another": {signed(func(q *http.Request) {
			q.Header.Set("Taskpro-Signature", other.request(good, noon).Header.Get("Taskpro-Signature"))
		}), 401},
		"another body": {signed(func(q *http.Request) {
			q.Body = s.request(good+" ", noon).Body
		}), 401},
		"another version": {signed(func(q *http.Request) {
			q.Header.Set("Taskpro-Signature", sign("taskpro-push-v2\n"+at+"\n"+encode(sum[:])))
		}), 401},
		"not JSON":             {s.request(`{"messages":`, noon), 400},
		"null":                 {s.request(`null`, noon), 400},
		"no messages":          {s.request(messages(), noon), 400},
		"101 messages":         {s.request(messages(make([]string, 101)...), noon), 400},
		"trailing data":        {s.request(good+`{}`, noon), 400},
		"unknown field":        {s.request(strings.Replace(good, `"handle"`, `"text":"secret","handle"`, 1), noon), 400},
		"other spelling":       {s.request(strings.Replace(good, `"handle"`, `"Handle"`, 1), noon), 400},
		"repeated field":       {s.request(strings.Replace(good, `"handle"`, `"handle":"b","handle"`, 1), noon), 400},
		"repeated list":        {s.request(strings.Replace(good, `{"messages"`, `{"messages":[],"messages"`, 1), noon), 400},
		"text, not an id":      {s.request(`{"messages":[{"handle":"a","notification":"Asha assigned you a task"}]}`, noon), 400},
		"no notification":      {s.request(`{"messages":[{"handle":"a"}]}`, noon), 400},
		"too large":            {s.request(good+strings.Repeat(" ", 33<<10), noon), 413},
		"another way to ask":   {httptest.NewRequest("GET", "/v1/push", nil), 405},
		"nothing at this path": {httptest.NewRequest("POST", "/v1/pushes", nil), 404},
	} {
		if status, body := do(r, c.req); status != c.want {
			t.Errorf("%s: got %d %s, want %d", name, status, body, c.want)
		}
	}
}

func TestRefusedRegistrations(t *testing.T) {
	r := &relay{now: time.Now}
	key := newServer(t).public()
	body := func(system, device, key string) string {
		return fmt.Sprintf(`{"system":%q,"device":%q,"server_key":%q}`, system, device, key)
	}
	for name, c := range map[string]struct {
		body string
		want int
	}{
		"unknown system":     {body("windows", "d", key), 400},
		"no device":          {body("ios", "", key), 400},
		"long device":        {body("ios", strings.Repeat("d", 1001), key), 400},
		"line break":         {body("ios", "d\n", key), 400},
		"zero byte":          {`{"system":"ios","device":"d\u0000","server_key":"` + key + `"}`, 400},
		"short key":          {body("ios", "d", "AAAA"), 400},
		"key with new line":  {body("ios", "d", key[:10]+"\n"+key[10:]), 400},
		"key with loose end": {body("ios", "d", key[:42]+"B"), 400},
		"unknown field":      {`{"name":"Asha",` + body("ios", "d", key)[1:], 400},
		"repeated field":     {`{"system":"android",` + body("ios", "d", key)[1:], 400},
		"trailing data":      {body("ios", "d", key) + "x", 400},
		"too large":          {body("ios", strings.Repeat("d", 33<<10), key), 413},
	} {
		if status, answer := do(r, httptest.NewRequest("POST", "/v1/devices", strings.NewReader(c.body))); status != c.want {
			t.Errorf("%s: got %d %s, want %d", name, status, answer, c.want)
		}
	}
}

func TestSeen(t *testing.T) {
	var s seen
	for _, c := range []struct {
		request byte
		after   time.Duration
		want    bool
	}{
		{1, 0, true}, {1, 0, false}, {2, 9 * time.Minute, true}, {1, 10 * time.Minute, false},
		{3, 11 * time.Minute, true}, {2, 19 * time.Minute, false}, // over a change of the maps
		{4, 23 * time.Minute, true}, {5, 34 * time.Minute, true},
	} {
		if got := s.first(digest{c.request}, noon.Add(c.after)); got != c.want {
			t.Errorf("request %d after %s: %t", c.request, c.after, got)
		}
	}
	if n := len(s.current) + len(s.previous); n != 2 {
		t.Errorf("%d requests are remembered, want 4 and 5", n)
	}
}

// A panic is logged by us, because the lines of net/http contain the client's address.
func TestPanicIsLoggedWithoutAddress(t *testing.T) {
	lines := captureLog(t)
	r := &relay{now: func() time.Time { return noon }} // no database, so the search panics
	req := newServer(t).request(messages("a"), noon)
	req.RemoteAddr = "192.0.2.7:1234"
	if status, body := do(r, req); status != 500 || !strings.Contains(lines.String(), "panic:") || strings.Contains(lines.String()+body, "192.0.2.7") {
		t.Errorf("%d %s\n%s", status, body, lines)
	}
}
