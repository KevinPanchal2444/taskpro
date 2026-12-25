package http

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/KevinPanchal2444/taskpro/server/internal/access"
)

// A client that hangs up is not a fault of the server, but a fault that happens meanwhile still is one.
func TestClientHangsUp(t *testing.T) {
	broken := errors.New("broken")
	for name, test := range map[string]struct {
		send  string
		cause func(*http.Request) error
		fault bool
	}{
		"while the server works": {"GET /work HTTP/1.1\r\nHost: example.com\r\n\r\n", func(r *http.Request) error {
			<-r.Context().Done()
			return fmt.Errorf("asking the database: %w", r.Context().Err())
		}, false},
		"in the middle of the body": {"GET /work HTTP/1.1\r\nHost: example.com\r\nContent-Length: 5\r\n\r\nab", func(r *http.Request) error {
			_, err := io.ReadAll(r.Body)
			return err
		}, false},
		"during a real fault": {"GET /work HTTP/1.1\r\nHost: example.com\r\n\r\n", func(r *http.Request) error {
			<-r.Context().Done()
			return broken
		}, true},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				s, log := newServer()
				s.mux.HandleFunc("GET /work", func(w http.ResponseWriter, r *http.Request) { Fail(w, r, test.cause(r)) })
				network, _, stop := run(t, s)
				conn, err := network.dial()
				if err != nil {
					t.Fatal(err)
				}
				if _, err := io.WriteString(conn, test.send); err != nil {
					t.Fatal(err)
				}
				synctest.Wait()
				conn.Close()
				synctest.Wait()
				if err := stop(); err != nil {
					t.Error(err)
				}
				if fault := strings.Contains(log.String(), `"level":"ERROR"`); fault != test.fault {
					t.Errorf("a fault in the log: %v, want %v\n%s", fault, test.fault, log)
				}
				if !test.fault && !strings.Contains(log.String(), `"route":"GET /work","status":0`) {
					t.Errorf("no line for the request: %s", log)
				}
			})
		})
	}
}

// Whoever asks /readyz may give up before the answer. That says nothing about the database, and must not hide that it hangs.
func TestNobodyWaitsForReady(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		healthy, healthyLog := newServer(Check{"database", func(ctx context.Context) error { return ctx.Err() }})
		hanging, hangingLog := newServer(Check{"database", func(ctx context.Context) error { <-ctx.Done(); return ctx.Err() }})
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		getWith(ctx, healthy, "/readyz")
		getWith(ctx, hanging, "/readyz")
		if strings.Contains(healthyLog.String(), "not ready") || !strings.Contains(hangingLog.String(), `"not ready","check":"database"`) {
			t.Error(healthyLog, hangingLog)
		}
	})
}

// PostgreSQL ends its statements by itself, but not when it is stopped or the network to it has gone.
func TestDatabaseThatHangs(t *testing.T) {
	hang := func(ctx context.Context) error { <-ctx.Done(); return fmt.Errorf("asking the database: %w", ctx.Err()) }
	for _, during := range []string{"session", "endpoint"} {
		synctest.Test(t, func(t *testing.T) {
			s, log := checked(func() {})
			if during == "session" {
				s.Session = func(ctx context.Context, _ string) (Session, error) { return Session{}, hang(ctx) }
			}
			account(s, "POST", "/api/v1/hanging", access.Self, func(ctx context.Context, _ *struct{}) (*struct{}, error) { return nil, hang(ctx) })
			ctx, cancel := context.WithTimeout(t.Context(), time.Hour)
			defer cancel()
			began := time.Now()
			a := send(s, post("/api/v1/hanging", "", nil).WithContext(ctx))
			if took := time.Since(began); a.Code != 503 || took < 16*time.Second || took > 25*time.Second || !strings.Contains(log.String(), "out of time") {
				t.Errorf("%s: %d after %v\n%s", during, a.Code, took, log)
			}
		})
	}
}
