// Package http is all that the outside can reach: routes, limits, and turning errors into answers.
package http

import (
	"context"
	"crypto/tls"
	"fmt"
	"io"
	"log"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/KevinPanchal2444/taskpro/server/internal/access"
	"github.com/KevinPanchal2444/taskpro/server/internal/feed"
	"github.com/KevinPanchal2444/taskpro/server/internal/imports"
	"github.com/KevinPanchal2444/taskpro/server/internal/webapp"
)

const (
	headerTime = 5 * time.Second
	bodyTime   = 30 * time.Second
	answerTime = time.Minute      // from the end of the header, so longer than bodyTime
	workTime   = 20 * time.Second // of an endpoint, and of looking for the session. More than one statement may take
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
	Parts
	mux                  *http.ServeMux
	api                  huma.API
	endpoints            map[string][]access.Permission // what handle has registered
	withoutEvent         map[string]string              // the endpoints of changeWithoutEvent, and why
	streams              *feed.Streams
	places, publicPlaces chan struct{} // one is taken for each request in progress
	limits               limits
	transfers, searches  queue
	promised             atomic.Int64 // bytes of the uploads in progress
	strangeProxy         sync.Once
	readiness            struct {
		sync.Mutex
		until time.Time
		yes   bool
	}
	origins *http.CrossOriginProtection
	name    string // of the address in the settings, without a port
}

func New(parts Parts) (*Server, error) {
	s := &Server{Parts: parts, mux: http.NewServeMux(), endpoints: map[string][]access.Permission{},
		withoutEvent: map[string]string{}, streams: feed.NewStreams(parts.DB),
		places: make(chan struct{}, maxInProgress), publicPlaces: make(chan struct{}, maxPublic), origins: http.NewCrossOriginProtection(),
		transfers: queue{most: 40, mostOf: maxTransfersOf, mayWait: 250}, // as many as a browser asks for at once over HTTP/2
		searches:  queue{most: 8, mostOf: 2, mayWait: 10}}                // half of the connections to the database
	// Behind a proxy that changes the host, the browser still names the address that people type.
	if err := s.origins.AddTrustedOrigin(parts.URL); err != nil {
		return nil, err
	}
	address, err := url.Parse(parts.URL)
	if err != nil {
		return nil, err
	}
	s.name = nameIn(address.Host)
	if s.Imports == nil {
		s.Imports = &imports.Service{DB: parts.DB, Files: parts.Files, MaxFile: parts.MaxFile}
	}
	if s.Session == nil && s.Accounts != nil {
		s.Session = s.Accounts.Session
	}
	s.api = newAPI(s)
	s.handle("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "ok\n") }, access.Public)
	s.handle("GET /readyz", s.ready, access.Public)
	s.mux.HandleFunc("/", webApp(webapp.Files())) // everything else
	account(s, "GET", "/.well-known/taskpro", access.Public, s.about)
	s.accountEndpoints()
	s.secondStepEndpoints()
	s.tokenEndpoints()
	s.providerEndpoints()
	s.adminEndpoints()
	s.deletingEndpoints()
	s.workspaceEndpoints()
	s.invitationEndpoints()
	s.projectEndpoints()
	s.statusEndpoints()
	s.taskEndpoints()
	s.labelEndpoints()
	s.linkEndpoints()
	s.inboxEndpoints()
	s.fieldEndpoints()
	s.viewEndpoints()
	s.listEndpoints()
	s.searchEndpoint()
	s.commentEndpoints()
	s.fileEndpoints()
	s.importEndpoints()
	s.exportEndpoints()
	s.webhookEndpoints()
	s.auditEndpoint()
	s.roleEndpoints()
	s.streamEndpoint()
	s.referencePages()
	return s, nil
}

// handle is the only way to an endpoint. It does not check the permissions; it notes them, and a test compares them
// with access/permissions.json.
func (s *Server) handle(pattern string, handler http.HandlerFunc, permission access.Permission, others ...access.Permission) {
	s.mux.HandleFunc(pattern, handler)
	s.endpoints[pattern] = append([]access.Permission{permission}, others...)
}

// ready tells the outside only yes or no. What is wrong stands in the log.
func (s *Server) ready(w http.ResponseWriter, r *http.Request) {
	// It goes on when the one who asked gives up. Otherwise the log would never name a database that hangs.
	ctx := context.WithoutCancel(r.Context())
	if !s.isReady(ctx) {
		Fail(w, r, Fault{Code: Busy})
		return
	}
	_, _ = io.WriteString(w, "ok\n")
}

// isReady lets everybody who asks within a second share one answer. Otherwise anybody could ask so often that it is no.
func (s *Server) isReady(ctx context.Context) bool {
	now := &s.readiness
	now.Lock()
	defer now.Unlock()
	if time.Now().Before(now.until) {
		return now.yes
	}
	ctx, cancel := context.WithTimeout(ctx, checkTime)
	defer cancel()
	now.yes = true
	for _, check := range s.Checks {
		if err := check.Run(ctx); err != nil {
			s.Log.Warn("not ready", "check", check.Name, "error", err.Error())
			now.yes = false
		}
	}
	now.until = time.Now().Add(time.Second)
	return now.yes
}

// Run answers requests until ctx ends. Then it takes no new ones and waits for the running ones.
// Streams would use up that time. They end through feed.Streams.Watch, which gets the same ctx.
func (s *Server) Run(ctx context.Context, listener net.Listener) error {
	go s.streams.Watch(ctx)
	return s.run(ctx, listener, s, nil)
}

func (s *Server) run(ctx context.Context, listener net.Listener, handler http.Handler, certificates *tls.Config) error {
	server := &http.Server{
		Handler:           handler,
		TLSConfig:         certificates,
		ReadHeaderTimeout: headerTime,
		ReadTimeout:       bodyTime,   // ends with the body, so streams may take longer
		WriteTimeout:      answerTime, // streams, uploads and downloads set their own
		IdleTimeout:       idleTime,
		MaxHeaderBytes:    16 << 10,
		ErrorLog:          log.New(serverLog{s.Log}, "", 0),
		// Otherwise net/http answers OPTIONS * itself, without a line in the log.
		DisableGeneralOptionsHandler: true,
	}
	failed := make(chan error, 1)
	go func() {
		if certificates == nil {
			failed <- server.Serve(listener)
		} else {
			failed <- server.ServeTLS(listener, "", "")
		}
	}()
	select {
	case err := <-failed:
		return err
	case <-ctx.Done():
	}
	s.Log.Info("stopping")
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
