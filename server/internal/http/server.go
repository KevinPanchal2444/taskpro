// Package http is all that the outside can reach: routes, limits, and turning errors into answers.
package http

import (
	"context"
	"fmt"
	"io"
	"log"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"time"
)

const (
	headerTime = 5 * time.Second
	bodyTime   = 30 * time.Second
	idleTime   = 2 * time.Minute
	stopTime   = 20 * time.Second
	checkTime  = 3 * time.Second // less than the 5 seconds that Docker waits
)

// Check is one thing that must work before the server is ready. Run must stop when its context ends.
type Check struct {
	Name string
	Run  func(context.Context) error
}

type Server struct {
	log    *slog.Logger
	mux    *http.ServeMux
	checks []Check
}

func New(log *slog.Logger, checks []Check) *Server {
	s := &Server{log, http.NewServeMux(), checks}
	s.mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "ok\n") })
	s.mux.HandleFunc("GET /readyz", s.ready)
	s.mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) { Fail(w, r, Fault{Code: NotFound}) })
	return s
}

// ready tells the outside only yes or no. What is wrong stands in the log.
func (s *Server) ready(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), checkTime)
	defer cancel()
	ready := true
	for _, check := range s.checks {
		if err := check.Run(ctx); err != nil {
			s.log.Warn("not ready", "check", check.Name, "error", err.Error())
			ready = false
		}
	}
	if !ready {
		Fail(w, r, Fault{Code: Busy})
		return
	}
	_, _ = io.WriteString(w, "ok\n")
}

type stoppingKey struct{}

// Stopping is closed when the server begins to stop. Streams must end then, so that they do not use up the time
// that other requests need to finish.
func Stopping(ctx context.Context) <-chan struct{} {
	stopping, _ := ctx.Value(stoppingKey{}).(<-chan struct{})
	return stopping
}

// Run answers requests until ctx ends. Then it takes no new ones and waits for the running ones.
func (s *Server) Run(ctx context.Context, listener net.Listener) error {
	stopping, stop := context.WithCancel(context.Background())
	defer stop()
	server := &http.Server{
		Handler:           s,
		ReadHeaderTimeout: headerTime,
		ReadTimeout:       bodyTime, // ends with the body, so streams may take longer
		IdleTimeout:       idleTime,
		MaxHeaderBytes:    16 << 10,
		ErrorLog:          log.New(serverLog{s.log}, "", 0),
		BaseContext: func(net.Listener) context.Context {
			return context.WithValue(context.Background(), stoppingKey{}, stopping.Done())
		},
	}
	server.RegisterOnShutdown(stop)
	failed := make(chan error, 1)
	go func() { failed <- server.Serve(listener) }()
	select {
	case err := <-failed:
		return err
	case <-ctx.Done():
	}
	s.log.Info("stopping")
	wait, cancel := context.WithTimeout(context.Background(), stopTime)
	defer cancel()
	if err := server.Shutdown(wait); err != nil {
		_ = server.Close()
		return fmt.Errorf("not all requests ended within %v, the rest was cut off: %w", stopTime, err)
	}
	return nil
}

// serverLog takes the messages of net/http. Most of them contain the client's address or what it has sent.
type serverLog struct{ log *slog.Logger }

func (l serverLog) Write(message []byte) (int, error) {
	text := strings.TrimSpace(string(message))
	if strings.HasPrefix(text, "http: Accept error") || strings.HasPrefix(text, "http: superfluous") {
		l.log.Warn(text)
	} else {
		l.log.Debug("a connection failed")
	}
	return len(message), nil
}
