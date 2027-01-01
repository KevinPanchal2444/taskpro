package http

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/KevinPanchal2444/taskpro/server/internal/db/dbtest"
	"github.com/KevinPanchal2444/taskpro/server/internal/webhooks"
)

func TestReady(t *testing.T) {
	var broken error
	asked := 0
	s, log := newServer(Check{"database", func(context.Context) error { asked++; return broken }}, Check{"other", func(context.Context) error { return nil }})
	if a := get(s, "/readyz"); a.Code != 200 {
		t.Errorf("all checks pass: %d", a.Code)
	}
	for range 100 {
		get(s, "/readyz")
	}
	if asked != 1 {
		t.Errorf("101 people within a second made %d checks", asked)
	}
	broken = errors.New("no way to db:5432")
	s.readiness.until = time.Now() // a second later
	a := get(s, "/readyz")
	if a.Code != 503 || a.Header().Get("Retry-After") == "" || strings.Contains(a.Body.String(), "database") || strings.Contains(a.Body.String(), "5432") {
		t.Errorf("a check fails: %d %s", a.Code, a.Body)
	}
	if !strings.Contains(log.String(), `"check":"database","error":"no way to db:5432"`) {
		t.Errorf("the log does not say what is wrong: %s", log)
	}
	if a := get(s, "/healthz"); a.Code != 200 {
		t.Errorf("the process runs, but /healthz says %d", a.Code)
	}
}

func TestReadyDoesNotWaitForever(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, _ := newServer(Check{"slow", func(ctx context.Context) error { <-ctx.Done(); return ctx.Err() }})
		start := time.Now()
		if a := get(s, "/readyz"); a.Code != 503 || time.Since(start) != 3*time.Second {
			t.Errorf("%d after %v", a.Code, time.Since(start))
		}
	})
}

func TestStop(t *testing.T) {
	for name, test := range map[string]struct {
		work, end time.Duration
		cut       bool
	}{
		"a request ends in time": {work: 19 * time.Second, end: 20 * time.Second},
		"a request takes longer": {work: time.Minute, end: 20 * time.Second, cut: true},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				s, _ := newServer()
				s.mux.HandleFunc("GET /work", func(w http.ResponseWriter, r *http.Request) {
					select {
					case <-r.Context().Done():
					case <-time.After(test.work):
					}
				})
				network, client, stop := run(t, s)
				work := make(chan error, 1)
				go func() {
					answer, err := client.Get("http://example.com/work")
					if err == nil {
						answer.Body.Close()
					}
					work <- err
				}()
				synctest.Wait()

				start := time.Now()
				err := stop()
				if took := time.Since(start); took > test.end || took < min(test.work, test.end) || (err != nil) != test.cut {
					t.Errorf("stopped after %v: %v", took, err)
				}
				if err := <-work; (err != nil) != test.cut {
					t.Errorf("the running request: %v", err)
				}
				if _, err := network.dial(); err == nil {
					t.Error("still takes new connections")
				}
			})
		})
	}
}

func TestTimeLimits(t *testing.T) {
	for name, test := range map[string]struct {
		send string
		end  time.Duration
	}{
		"slow header": {"GET /healthz HTTP/1.1\r\nHost: example.com\r\n", 5 * time.Second},
		"slow body":   {"POST /body HTTP/1.1\r\nHost: example.com\r\nContent-Length: 5\r\n\r\nab", 30 * time.Second},
		"no request":  {"GET /healthz HTTP/1.1\r\nHost: example.com\r\n\r\n", 2 * time.Minute},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				s, _ := newServer()
				s.mux.HandleFunc("POST /body", func(w http.ResponseWriter, r *http.Request) {
					if _, err := io.ReadAll(r.Body); err == nil {
						t.Error("half a body was accepted")
					}
				})
				network, _, stop := run(t, s)
				conn, err := network.dial()
				if err != nil {
					t.Fatal(err)
				}
				start := time.Now()
				go io.WriteString(conn, test.send)
				_, _ = io.Copy(io.Discard, conn) // until the server closes the connection
				if took := time.Since(start); took < test.end || took > test.end+time.Second {
					t.Errorf("closed after %v, not %v", took, test.end)
				}
				if err := stop(); err != nil {
					t.Error(err)
				}
			})
		})
	}
}

// Whoever asks and never takes the answer must not hold a connection for ever, or hold up a stop.
func TestClientThatDoesNotRead(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, _ := newServer()
		network, _, stop := run(t, s)
		conn, err := network.dial()
		if err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(conn, "GET /healthz HTTP/1.1\r\nHost: example.com\r\n\r\n"); err != nil {
			t.Fatal(err)
		}
		time.Sleep(61 * time.Second)
		if n, err := conn.Read(make([]byte, 1)); err == nil {
			t.Errorf("still open, %d bytes came", n)
		}
		if err := stop(); err != nil {
			t.Error(err)
		}
	})
}

func TestStreamOutlivesTheTimeLimits(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, _ := newServer()
		s.mux.HandleFunc("GET /stream", func(w http.ResponseWriter, r *http.Request) {
			_ = http.NewResponseController(w).SetWriteDeadline(time.Time{}) // as feed.Streams does
			for range 30 {
				select {
				case <-r.Context().Done():
					return
				case <-time.After(time.Minute):
				}
				_, _ = io.WriteString(w, "x")
				if err := http.NewResponseController(w).Flush(); err != nil {
					t.Error(err)
				}
			}
		})
		_, client, stop := run(t, s)
		answer, err := client.Get("http://example.com/stream")
		if err != nil {
			t.Fatal(err)
		}
		content, err := io.ReadAll(answer.Body)
		if len(content) != 30 || err != nil {
			t.Errorf("%d of 30 pieces arrived: %v", len(content), err)
		}
		_ = stop()
	})
}

func TestHeaderIsLimited(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, _ := newServer()
		_, client, stop := run(t, s)
		request, _ := http.NewRequest("GET", "http://example.com/healthz", nil)
		request.Header.Set("X-Large", strings.Repeat("a", 21<<10))
		if answer, err := client.Do(request); err != nil || answer.StatusCode != http.StatusRequestHeaderFieldsTooLarge {
			t.Errorf("%v %v", answer, err)
		}
		_ = stop()
	})
}

// Requests without a path have a line in the log, and what stands in place of the path does not.
func TestOddRequests(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, log := newServer()
		s.mux.HandleFunc("/invite/{token}/", func(http.ResponseWriter, *http.Request) {})
		network, _, stop := run(t, s)
		for i, line := range []string{"OPTIONS *", "CONNECT /invite/MARKED", "CONNECT MARKED:443"} {
			conn, err := network.dial()
			if err != nil {
				t.Fatal(err)
			}
			if _, err := io.WriteString(conn, line+" HTTP/1.1\r\nHost: example.com\r\nConnection: close\r\n\r\n"); err != nil {
				t.Fatal(err)
			}
			answer, err := io.ReadAll(conn)
			if err != nil || !strings.HasPrefix(string(answer), "HTTP/1.1 4") {
				t.Errorf("%s: %q %v", line, answer, err)
			}
			synctest.Wait()
			if n := strings.Count(log.String(), `"msg":"request"`); n != i+1 {
				t.Errorf("%s: %d lines in the log, not %d", line, n, i+1)
			}
		}
		if err := stop(); err != nil {
			t.Error(err)
		}
		if strings.Contains(log.String(), "MARKED") {
			t.Error(log)
		}
	})
}

// What net/http has to say goes to our log, and not to the standard error output with the client's address.
func TestLibraryUsesOurLog(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, log := newServer()
		s.mux.HandleFunc("GET /twice", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(204); w.WriteHeader(204) })
		_, client, stop := run(t, s)
		if _, err := client.Get("http://example.com/twice"); err != nil {
			t.Error(err)
		}
		_ = stop()
		if !strings.Contains(log.String(), "superfluous") {
			t.Error(log)
		}
	})
}

func TestMessagesOfTheLibrary(t *testing.T) {
	log := &lines{}
	l := serverLog{slog.New(slog.NewJSONHandler(log, &slog.HandlerOptions{Level: slog.LevelDebug}))}
	_, _ = l.Write([]byte("http: TLS handshake error from 192.0.2.7:4711: EOF\n"))
	_, _ = l.Write([]byte("http: Accept error: too many open files; retrying in 5ms\n"))
	if strings.Contains(log.String(), "192.0.2.7") || !strings.Contains(log.String(), "too many open files") {
		t.Error(log)
	}
}

// lines is a log that several goroutines may write.
type lines struct {
	mu   sync.Mutex
	text bytes.Buffer
}

func (l *lines) Write(b []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.text.Write(b)
}

func (l *lines) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.text.String()
}

func newServer(checks ...Check) (*Server, *lines) {
	log := &lines{}
	return newServerWith(Parts{Log: slog.New(slog.NewJSONHandler(log, nil)), Checks: checks}), log
}

func newServerWith(parts Parts) *Server {
	parts.URL = "https://example.com"
	parts.Webhooks = &webhooks.Service{DB: parts.DB, SecretKey: dbtest.Key}
	s, err := New(parts)
	if err != nil {
		panic(err)
	}
	return s
}

// run starts s on a network in memory, so that the tests can use the clock of synctest.
func run(t *testing.T, s *Server) (network *memory, client *http.Client, stop func() error) {
	network = &memory{conns: make(chan net.Conn), closed: make(chan struct{})}
	transport := &http.Transport{DisableKeepAlives: true, DialContext: func(context.Context, string, string) (net.Conn, error) { return network.dial() }}
	ctx, cancel := context.WithCancel(t.Context())
	ended := make(chan error, 1)
	go func() { ended <- s.Run(ctx, network) }()
	return network, &http.Client{Transport: transport}, func() error { cancel(); return <-ended }
}

type memory struct {
	conns  chan net.Conn
	closed chan struct{}
	once   sync.Once
}

func (m *memory) dial() (net.Conn, error) {
	client, server := net.Pipe()
	select {
	case m.conns <- server:
		return client, nil
	case <-m.closed:
		return nil, net.ErrClosed
	}
}

func (m *memory) Accept() (net.Conn, error) {
	select {
	case conn := <-m.conns:
		return conn, nil
	case <-m.closed:
		return nil, net.ErrClosed
	}
}

func (m *memory) Close() error { m.once.Do(func() { close(m.closed) }); return nil }

func (m *memory) Addr() net.Addr { return &net.TCPAddr{} }
