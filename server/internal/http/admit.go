package http

import (
	"bytes"
	"errors"
	"io"
	"mime"
	"net/http"
	"net/netip"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/KevinPanchal2444/taskpro/server/internal/access"
)

const (
	cookieName = "__Host-taskpro"
	maxBody    = 1 << 20
	smallBody  = 16 << 10

	// The last of 256 requests waits about 0.8 seconds for one of the 16 connections to the database.
	maxInProgress = 256
	// Places of their own, so that signing in works while the others are taken.
	maxPublic = 32
	perMinute = 600
)

// admit checks everything about a request that needs no knowledge of the endpoint, and then calls next. The cheapest
// checks come first. Whoever is not signed in cannot hold a place by sending slowly.
func (s *Server) admit(w http.ResponseWriter, r *http.Request, p access.Permission, next func()) error {
	small := r.ContentLength >= 0 && r.ContentLength <= smallBody
	if r.ContentLength > maxBody || p == access.Public && !small {
		return Fault{Code: TooLarge}
	}
	if kind, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type")); r.ContentLength != 0 && kind != "application/json" {
		return Fault{Code: UnsupportedMediaType}
	}
	places := s.places
	if p == access.Public {
		places = s.publicPlaces
		if err := s.limits.count(network(s.client(r))); err != nil {
			return err
		}
	}
	if len(places) == cap(places) {
		return Fault{Code: Busy}
	}
	if small {
		if err := readBody(w, r); err != nil {
			return err
		}
	}
	select {
	case places <- struct{}{}:
		defer func() { <-places }()
	default:
		return Fault{Code: Busy}
	}
	if p != access.Public {
		cookie, err := r.Cookie(cookieName)
		if err != nil {
			return Fault{Code: NotSignedIn}
		}
		session, err := s.Session(r.Context(), cookie.Value)
		if err != nil {
			return err
		}
		if err := s.limits.count(session.User.String()); err != nil {
			return err
		}
		if p == access.Instance && !session.InstanceAdmin {
			return Fault{Code: Forbidden}
		}
		answerOf(r.Context()).session = session
	}
	if !small {
		if err := readBody(w, r); err != nil {
			return err
		}
	}
	next()
	return nil
}

// readBody takes the whole body into memory. Whatever goes wrong with it is the client's fault.
func readBody(w http.ResponseWriter, r *http.Request) error {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBody))
	if _, large := errors.AsType[*http.MaxBytesError](err); large {
		return Fault{Code: TooLarge}
	}
	if errors.Is(err, os.ErrDeadlineExceeded) {
		panic(http.ErrAbortHandler) // too slow, so the connection is cut
	}
	if err != nil {
		return Fault{Code: ValidationFailed}
	}
	r.Body = io.NopCloser(bytes.NewReader(body))
	return nil
}

// client is the address that a request comes from. Only the proxies in the settings are believed when they name another.
func (s *Server) client(r *http.Request) netip.Addr {
	peer, _ := netip.ParseAddrPort(r.RemoteAddr)
	at := peer.Addr().Unmap().WithZone("")
	for _, before := range slices.Backward(strings.Split(strings.Join(r.Header.Values("X-Forwarded-For"), ","), ",")) {
		named, err := netip.ParseAddr(strings.TrimSpace(before))
		if err != nil || !slices.ContainsFunc(s.Proxies, func(p netip.Prefix) bool { return p.Contains(at) }) {
			break
		}
		at = named.Unmap().WithZone("")
	}
	return at
}

// network is an IPv4 address, or the 64 bits of an IPv6 address that one customer of a provider gets.
func network(at netip.Addr) string {
	if at.Is6() {
		return netip.PrefixFrom(at, 64).Masked().String()
	}
	return at.String()
}

// limits counts requests minute by minute. It is empty after a restart; the limits on guessing are in the database.
type limits struct {
	mutex  sync.Mutex
	end    time.Time
	counts map[string]int
}

func (l *limits) count(who string) error {
	l.mutex.Lock()
	defer l.mutex.Unlock()
	now := time.Now()
	if !now.Before(l.end) {
		l.end, l.counts = now.Add(time.Minute), map[string]int{}
	}
	if l.counts[who]++; l.counts[who] > perMinute {
		return Fault{Code: TooManyRequests, RetryAfter: l.end.Sub(now)}
	}
	return nil
}
