package http

import (
	"context"
	"crypto/tls"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

// runEncrypted starts s on two networks in memory. The client trusts it and speaks HTTP/2 if the server does.
func runEncrypted(t *testing.T, s *Server, challenge http.Handler) (plain, encrypted *memory, client *http.Client, stop func() error) {
	t.Helper()
	sample := httptest.NewUnstartedServer(nil) // has a certificate for example.com
	sample.StartTLS()
	sample.Close()
	config := &tls.Config{Certificates: sample.TLS.Certificates}
	plain = &memory{conns: make(chan net.Conn), closed: make(chan struct{})}
	encrypted = &memory{conns: make(chan net.Conn), closed: make(chan struct{})}
	trust := sample.Client().Transport.(*http.Transport).TLSClientConfig.RootCAs
	client = &http.Client{
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		Transport: &http.Transport{
			TLSClientConfig: &tls.Config{RootCAs: trust}, ForceAttemptHTTP2: true,
			DialContext: func(_ context.Context, _, address string) (net.Conn, error) {
				if strings.HasSuffix(address, ":443") {
					return encrypted.dial()
				}
				return plain.dial()
			},
		},
	}
	ctx, cancel := context.WithCancel(t.Context())
	ended := make(chan error, 1)
	go func() { ended <- s.RunEncrypted(ctx, plain, encrypted, config, challenge, "https://example.com") }()
	return plain, encrypted, client, func() error { client.CloseIdleConnections(); cancel(); return <-ended }
}

func TestDoor(t *testing.T) {
	challenge := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "token") })
	for name, test := range map[string]struct {
		challenge             http.Handler
		method, address, host string
		status                int
		want                  string // the body, or where to go
	}{
		"health":             {nil, "GET", "/healthz", "", 200, "ok\n"},
		"a page":             {nil, "GET", "/p/WEB-1?a=b%20c", "", 308, "https://example.com/p/WEB-1?a=b%20c"},
		"ready":              {nil, "GET", "/readyz", "", 308, "https://example.com/readyz"},
		"a change":           {nil, "POST", "/api/v1/tasks", "", 308, "https://example.com/api/v1/tasks"},
		"a foreign name":     {nil, "GET", "/", "attacker.test", 308, "https://example.com/"},
		"a name in the path": {nil, "GET", "//attacker.test/", "", 308, "https://example.com//attacker.test/"},
		"the authority":      {challenge, "GET", "/.well-known/acme-challenge/x", "", 200, "token"},
		"without authority":  {nil, "GET", "/.well-known/acme-challenge/x", "", 308, "https://example.com/.well-known/acme-challenge/x"},
	} {
		s, _ := newServer()
		request := httptest.NewRequest(test.method, "http://example.com/", nil)
		request.URL.Path, request.URL.RawQuery, _ = strings.Cut(test.address, "?")
		if test.host != "" {
			request.Host = test.host
		}
		a := httptest.NewRecorder()
		s.door(test.challenge, "https://example.com")(a, request)
		if got := a.Header().Get("Location"); a.Code != test.status || got != test.want && a.Body.String() != test.want {
			t.Errorf("%s: %d %q %s", name, a.Code, got, a.Body)
		}
	}
}

func TestEncrypted(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, _ := newServer()
		s.mux.HandleFunc("GET /stream", func(w http.ResponseWriter, _ *http.Request) {
			_ = http.NewResponseController(w).SetWriteDeadline(time.Time{}) // as feed.Streams does
			for range 30 {
				time.Sleep(time.Minute)
				_, _ = io.WriteString(w, "x")
				_ = http.NewResponseController(w).Flush()
			}
		})
		plain, encrypted, client, stop := runEncrypted(t, s, nil)
		answer, err := client.Get("https://example.com/readyz")
		if err != nil || answer.StatusCode != 200 || answer.ProtoMajor != 2 {
			t.Fatal(answer, err)
		}
		answer, err = client.Get("http://example.com/readyz")
		if err != nil || answer.StatusCode != http.StatusPermanentRedirect {
			t.Fatal(answer, err)
		}
		answer.Body.Close()
		answer, err = client.Get("https://example.com/stream")
		if err != nil {
			t.Fatal(err)
		}
		if content, err := io.ReadAll(answer.Body); len(content) != 30 || err != nil {
			t.Errorf("%d of 30 pieces of a stream arrived: %v", len(content), err)
		}
		request, _ := http.NewRequest("GET", "https://example.com/healthz", nil)
		request.Header.Set("X-Large", strings.Repeat("a", 21<<10))
		// In HTTP/2 the server names its limit, and the client does not even try.
		if answer, err := client.Do(request); err == nil || !strings.Contains(err.Error(), "larger than peer's advertised limit") {
			t.Errorf("a large header: %v %v", answer, err)
		}
		old := tls.Client(must(encrypted.dial()), &tls.Config{MaxVersion: tls.VersionTLS11, InsecureSkipVerify: true})
		if err := old.Handshake(); err == nil {
			t.Error("TLS 1.1 was accepted")
		}
		if err := stop(); err != nil {
			t.Error(err)
		}
		for name, network := range map[string]*memory{"plain": plain, "encrypted": encrypted} {
			if _, err := network.dial(); err == nil {
				t.Errorf("the %s one still takes connections", name)
			}
		}
	})
}

// The limits of TestTimeLimits hold on both ports.
func TestTimeLimitsOfBothPorts(t *testing.T) {
	const slow, half = "GET /healthz HTTP/1.1\r\nHost: example.com\r\n", "POST /body HTTP/1.1\r\nHost: example.com\r\nContent-Length: 5\r\n\r\nab"
	for name, test := range map[string]struct {
		encrypted, shaken bool
		send              string
		end               time.Duration
	}{
		"plain, slow header":      {false, false, slow, 5 * time.Second},
		"plain, no request":       {false, false, slow + "\r\n", 2 * time.Minute},
		"encrypted, no handshake": {true, false, "", 5 * time.Second},
		"encrypted, slow header":  {true, true, slow, 5 * time.Second},
		"encrypted, slow body":    {true, true, half, 30 * time.Second},
		"encrypted, no request":   {true, true, slow + "\r\n", 2 * time.Minute},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				s, _ := newServer()
				s.mux.HandleFunc("POST /body", func(_ http.ResponseWriter, r *http.Request) { _, _ = io.ReadAll(r.Body) })
				plain, encrypted, _, stop := runEncrypted(t, s, nil)
				network := plain
				if test.encrypted {
					network = encrypted
				}
				conn := must(network.dial())
				if test.shaken {
					conn = tls.Client(conn, &tls.Config{InsecureSkipVerify: true})
				}
				start := time.Now()
				go func() { _, _ = io.WriteString(conn, test.send) }()
				_, _ = io.Copy(io.Discard, conn) // until the server closes the connection
				if took := time.Since(start); took < test.end || took > test.end+6*time.Second {
					t.Errorf("closed after %v, not %v", took, test.end)
				}
				if err := stop(); err != nil {
					t.Error(err)
				}
			})
		})
	}
}

func must(conn net.Conn, err error) net.Conn {
	if err != nil {
		panic(err)
	}
	return conn
}
