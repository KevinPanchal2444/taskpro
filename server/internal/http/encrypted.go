package http

import (
	"context"
	"crypto/tls"
	"net"
	"net/http"
	"strings"

	"golang.org/x/sync/errgroup"
)

// RunEncrypted is like Run, on the listener encrypted. The other one answers only /healthz and, if challenge is not nil,
// the question with which a certificate authority checks who has the name. It sends everybody else to url.
func (s *Server) RunEncrypted(ctx context.Context, plain, encrypted net.Listener, certificates *tls.Config, challenge http.Handler, url string) error {
	both, ctx := errgroup.WithContext(ctx)
	go s.streams.Watch(ctx)
	both.Go(func() error { return s.run(ctx, encrypted, s, certificates) })
	both.Go(func() error { return s.run(ctx, plain, s.door(challenge, url), nil) })
	return both.Wait()
}

func (s *Server) door(challenge http.Handler, url string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/healthz":
			s.ServeHTTP(w, r)
		case challenge != nil && strings.HasPrefix(r.URL.Path, "/.well-known/acme-challenge/"):
			challenge.ServeHTTP(w, r)
		default:
			// The name comes from the settings, because the client could send any. The slash keeps "*" out of the name.
			http.Redirect(w, r, url+"/"+strings.TrimPrefix(r.URL.RequestURI(), "/"), http.StatusPermanentRedirect) // #nosec G710 -- the name in front is fixed
		}
	}
}
