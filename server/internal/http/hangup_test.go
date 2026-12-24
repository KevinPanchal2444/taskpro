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
)

// A client that hangs up is not a fault of the server, but a fault that happens meanwhile still is one.
func TestClientHangsUp(t *testing.T) {
	broken := errors.New("broken")
	for name, test := range map[string]struct {
		send  string
		cause func(*http.Request) error
		fault bool
	}{
		"while the server works": {"GET /work HTTP/1.1\r\nHost: test\r\n\r\n", func(r *http.Request) error {
			<-r.Context().Done()
			return fmt.Errorf("asking the database: %w", r.Context().Err())
		}, false},
		"in the middle of the body": {"GET /work HTTP/1.1\r\nHost: test\r\nContent-Length: 5\r\n\r\nab", func(r *http.Request) error {
			_, err := io.ReadAll(r.Body)
			return err
		}, false},
		"during a real fault": {"GET /work HTTP/1.1\r\nHost: test\r\n\r\n", func(r *http.Request) error {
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

// Docker gives up on /readyz after a while. That says nothing about the database.
func TestNobodyWaitsForReady(t *testing.T) {
	s, log := newServer(Check{"database", func(ctx context.Context) error { return ctx.Err() }})
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	func() {
		defer func() { _ = recover() }()
		getWith(ctx, s, "/readyz")
	}()
	if strings.Contains(log.String(), "not ready") {
		t.Error(log)
	}
}
