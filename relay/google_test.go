package main

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json/v2"
	"encoding/pem"
	"io"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
)

var (
	noon         = time.Unix(1798070400, 0)
	notification = uuid.MustParse("0198f3a0-7c1e-7b52-9d4e-3f6a5b8c7d10")
)

// fakeGoogle takes the requests that were meant for Google's real addresses. The device id chooses the answer.
type fakeGoogle struct {
	*google
	server      *httptest.Server
	tokens      atomic.Int32
	tokenAnswer atomic.Pointer[string]
	tokenGate   chan struct{} // a fetch waits until it is closed
	mu          sync.Mutex
	messages    []string // whole requests
	assertion   string
	open, most  int
}

const goodToken = `{"access_token":"test-access","expires_in":3600,"token_type":"Bearer"}`

var googleAnswers = map[string]struct {
	status int
	body   string
}{
	"gone":         {404, `{"error":{"code":404,"status":"NOT_FOUND","details":[{"@type":"type.googleapis.com/google.firebase.fcm.v1.FcmError","errorCode":"UNREGISTERED"}]}}`},
	"no-project":   {404, `{"error":{"code":404,"status":"NOT_FOUND"}}`},
	"invalid":      {400, `{"error":{"code":400,"status":"INVALID_ARGUMENT","details":[{"@type":"type.googleapis.com/google.firebase.fcm.v1.FcmError","errorCode":"INVALID_ARGUMENT"}]}}`},
	"too-many":     {429, `{"error":{"code":429,"details":[{"errorCode":"QUOTA_EXCEEDED"}]}}`},
	"withdrawn":    {401, `{"error":{"code":401,"status":"UNAUTHENTICATED"}}`},
	"broken":       {503, `<html>not JSON</html>`},
	"sent-further": {307, ``},
}

func startGoogle(t *testing.T) *fakeGoogle {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	f := &fakeGoogle{tokenGate: make(chan struct{})}
	close(f.tokenGate)
	f.server = httptest.NewServer(f)
	t.Cleanup(f.server.Close)
	if f.google, err = newGoogle(account(t, key), f); err != nil {
		t.Fatal(err)
	}
	return f
}

func account(t *testing.T, key any) []byte {
	t.Helper()
	der, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	file, err := json.Marshal(map[string]string{"type": "service_account", "project_id": "test-project", "client_email": "relay@test-project.example",
		"private_key": string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}))})
	if err != nil {
		t.Fatal(err)
	}
	return file
}

func (f *fakeGoogle) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.URL.Scheme != "https" {
		panic("not encrypted: " + r.URL.String())
	}
	r = r.Clone(r.Context())
	r.Host, r.URL.Scheme, r.URL.Host = r.URL.Host, "http", f.server.Listener.Addr().String()
	return http.DefaultTransport.RoundTrip(r)
}

func (f *fakeGoogle) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	whole, _ := httputil.DumpRequest(r, true)
	if r.Host == "oauth2.googleapis.com" && r.URL.Path == "/token" {
		f.tokens.Add(1)
		<-f.tokenGate
		f.mu.Lock()
		f.assertion = r.PostFormValue("assertion")
		f.mu.Unlock()
		if other := f.tokenAnswer.Load(); other != nil {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = io.WriteString(w, *other)
			return
		}
		_, _ = io.WriteString(w, goodToken)
		return
	}
	f.mu.Lock()
	f.messages = append(f.messages, strings.ReplaceAll(string(whole), "\r\n", "\n"))
	f.open++
	f.most = max(f.most, f.open)
	f.mu.Unlock()
	defer func() { f.mu.Lock(); f.open--; f.mu.Unlock() }()
	var in struct {
		Message struct {
			Token string `json:"token"`
		} `json:"message"`
	}
	if err := json.UnmarshalRead(r.Body, &in); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	switch in.Message.Token {
	case "slow":
		<-r.Context().Done()
	case "hangs-up":
		panic(http.ErrAbortHandler)
	case "half-answer":
		w.Header().Set("Content-Length", "100")
		_, _ = io.WriteString(w, `{"name":`)
	case "short-wait":
		time.Sleep(20 * time.Millisecond)
	}
	if a, special := googleAnswers[in.Message.Token]; special {
		w.Header().Set("Location", "https://elsewhere.example/")
		w.WriteHeader(a.status)
		_, _ = io.WriteString(w, a.body)
	}
}

func (f *fakeGoogle) received() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.messages
}

// These files go onto the privacy page. Nothing else may reach Google.
func TestWhatGoogleReceives(t *testing.T) {
	for _, system := range []string{"android", "ios"} {
		f := startGoogle(t)
		if o := f.send(t.Context(), "test-access", device{system, "test-device"}, notification, noon); o != (outcome{result: sent}) {
			t.Errorf("%s: %+v", system, o)
		}
		want, err := os.ReadFile("testdata/" + system + ".txt")
		if err != nil {
			t.Fatal(err)
		}
		if got := f.received(); len(got) != 1 || got[0]+"\n" != string(want) {
			t.Errorf("%s: got\n%s\nwant\n%s", system, got, want)
		}
	}
}

func TestDeviceIDCannotChangeTheMessage(t *testing.T) {
	text, err := message(device{"android", `a","topic":"all\`}, notification, noon)
	if err != nil {
		t.Fatal(err)
	}
	var in struct {
		Message map[string]any `json:"message"`
	}
	if err := json.Unmarshal([]byte(text), &in); err != nil || in.Message["token"] != `a","topic":"all\` || in.Message["topic"] != nil {
		t.Errorf("%v: %s", err, text)
	}
}

func TestAnswersOfGoogle(t *testing.T) {
	f := startGoogle(t)
	f.client.Timeout = 300 * time.Millisecond
	for id, want := range map[string]outcome{
		"works":        {result: sent},
		"half-answer":  {result: sent},
		"gone":         {result: unknown},
		"no-project":   {later, `google: 404 ""`},
		"invalid":      {later, `google: 400 "INVALID_ARGUMENT"`},
		"too-many":     {later, `google: 429 "QUOTA_EXCEEDED"`},
		"withdrawn":    {later, `google: 401 ""`},
		"broken":       {later, `google: 503 ""`},
		"sent-further": {later, `google: 307 ""`},
		"slow":         {later, "google: too slow"},
		"hangs-up":     {later, "google: no connection"},
	} {
		if got := f.send(t.Context(), "test-access", device{"ios", id}, notification, noon); got != want {
			t.Errorf("%s: got %+v, want %+v", id, got, want)
		}
	}
}

func TestToken(t *testing.T) {
	f := startGoogle(t)
	f.tokenGate = make(chan struct{})

	// One of them gives up. The others still get the token, and Google is asked once.
	ctx, cancel := context.WithCancel(t.Context())
	gaveUp := make(chan string)
	go func() { _, fault := f.token(ctx); gaveUp <- fault }()
	waitFor(t, func() bool { return f.tokens.Load() > 0 })
	cancel()
	if fault := <-gaveUp; fault != "google token: cancelled" {
		t.Error(fault)
	}
	var all sync.WaitGroup
	for range 50 {
		all.Go(func() {
			if token, fault := f.token(t.Context()); token != "test-access" || fault != "" {
				t.Error(token, fault)
			}
		})
	}
	time.Sleep(50 * time.Millisecond) // lets most of them wait; those that come later find the kept token
	close(f.tokenGate)
	all.Wait()
	if n := f.tokens.Load(); n != 1 {
		t.Errorf("asked %d times", n)
	}
	if left := time.Until(f.until); left < 54*time.Minute || left > 55*time.Minute {
		t.Errorf("kept for %s", left)
	}
	f.checkAssertion(t)
	// Somebody found no token, and before they could ask, the others had one.
	if got := f.fetchToken(); got != [2]string{"test-access", ""} || f.tokens.Load() != 1 {
		t.Errorf("late: %q, asked %d times", got, f.tokens.Load())
	}

	f.until = time.Now()
	bad := `{"error":"invalid_grant","error_description":"secret detail"}`
	f.tokenAnswer.Store(&bad)
	if _, fault := f.token(t.Context()); fault != `google token: 400 "invalid_grant"` {
		t.Error(fault)
	}
	f.tokenAnswer.Store(nil)
	if token, fault := f.token(t.Context()); token != "test-access" || fault != "" || f.tokens.Load() != 3 {
		t.Error("a fault must not be kept:", token, fault, f.tokens.Load())
	}
}

func TestRefusedTokenIsDropped(t *testing.T) {
	f := startGoogle(t)
	for i, c := range []struct {
		refused string
		want    int32 // how often a token was fetched afterwards
	}{{"none yet", 1}, {"an older one", 1}, {"test-access", 2}} {
		if o := f.send(t.Context(), c.refused, device{"ios", "withdrawn"}, notification, noon); o.result != later {
			t.Errorf("%d: %+v", i, o)
		}
		if token, fault := f.token(t.Context()); token != "test-access" || fault != "" || f.tokens.Load() != c.want {
			t.Errorf("after %s: %q %q, fetched %d times", c.refused, token, fault, f.tokens.Load())
		}
	}
}

func waitFor(t *testing.T, done func() bool) {
	t.Helper()
	for end := time.Now().Add(5 * time.Second); !done(); time.Sleep(time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("waited in vain")
		}
	}
}

func (f *fakeGoogle) checkAssertion(t *testing.T) {
	t.Helper()
	parts := strings.Split(f.assertion, ".")
	if len(parts) != 3 {
		t.Fatalf("not a JWT: %q", f.assertion)
	}
	var raw [3][]byte
	for i := range parts {
		var err error
		if raw[i], err = base64.RawURLEncoding.DecodeString(parts[i]); err != nil {
			t.Fatal(err)
		}
	}
	sum := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	if err := rsa.VerifyPKCS1v15(&f.key.PublicKey, crypto.SHA256, sum[:], raw[2]); err != nil {
		t.Error(err)
	}
	var claims map[string]any
	if err := json.Unmarshal(raw[1], &claims); err != nil {
		t.Fatal(err)
	}
	issued, _ := claims["iat"].(float64)
	expires, _ := claims["exp"].(float64)
	if string(raw[0]) != `{"alg":"RS256","typ":"JWT"}` || len(claims) != 5 || claims["iss"] != "relay@test-project.example" ||
		claims["scope"] != "https://www.googleapis.com/auth/firebase.messaging" || claims["aud"] != "https://oauth2.googleapis.com/token" ||
		expires-issued != 3600 || time.Since(time.Unix(int64(issued), 0)) > time.Minute {
		t.Errorf("header %s, claims %v", raw[0], claims)
	}
}

func TestBadAccountFile(t *testing.T) {
	for _, file := range []string{``, `{}`, `{"project_id":"p","client_email":"e","private_key":"SECRET"}`,
		`{"project_id":"p","client_email":"e","private_key":"-----BEGIN PRIVATE KEY-----\nU0VDUkVU\n-----END PRIVATE KEY-----\n"}`} {
		if _, err := newGoogle([]byte(file), nil); err == nil || strings.Contains(err.Error(), "SECRET") {
			t.Errorf("%s: %v", url.QueryEscape(file), err)
		}
	}
}
