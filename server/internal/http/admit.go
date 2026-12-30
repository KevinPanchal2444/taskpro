package http

import (
	"bytes"
	"context"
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
	"github.com/KevinPanchal2444/taskpro/server/internal/identity"
)

const (
	cookieName = "__Host-taskpro"
	// personHeader names the person whose page sends the request. The web app sends it as soon as it knows them. The apps
	// need none, because each of their tokens belongs to one account.
	personHeader = "Taskpro-Person"
	maxBody      = 1 << 20
	smallBody    = 16 << 10

	// The last of 256 requests waits about 0.8 seconds for one of the 16 connections to the database.
	maxInProgress = 256
	// Places of their own, so that signing in works while the others are taken.
	maxPublic = 32
	perMinute = 600
	// How many of the 256 places one person can take, for example by sending large bodies slowly.
	maxPerPerson = 32
	// Whoever has this much waiting in memory, for example by reading slowly, first has to take it.
	maxUnread = 16 << 20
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
	places, token, failures := s.places, "", ""
	if from := identity.Network(s.client(r)); p == access.Public {
		places = s.publicPlaces
		if err := s.limits.count(from, 1); err != nil {
			return err
		}
	} else {
		var err error
		if token, failures, err = s.tokenOf(r, from); err != nil {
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
		session, err := s.sessionOf(r, token, failures)
		if err != nil {
			return err
		}
		person := session.UserID.String()
		if !s.limits.enter(person) {
			return Fault{Code: Busy}
		}
		defer s.limits.leave(person)
		if p == access.Instance && !session.IsInstanceAdmin {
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

// tokenOf takes the session out of the cookie. Looking for one costs a query, so a network cannot guess without end. Only
// wrong ones count: a whole office can have one address.
func (s *Server) tokenOf(r *http.Request, from string) (token, failures string, err error) {
	cookie, err := r.Cookie(cookieName)
	if err != nil {
		return "", "", Fault{Code: NotSignedIn}
	}
	failures = "failed " + from
	return cookie.Value, failures, s.limits.count(failures, 0)
}

func (s *Server) sessionOf(r *http.Request, token, failures string) (Session, error) {
	ctx, cancel := context.WithTimeout(r.Context(), workTime)
	defer cancel()
	session, err := s.Session(ctx, token)
	if err != nil {
		if errors.Is(err, identity.ErrRefused) {
			_ = s.limits.count(failures, 1)
		}
		return Session{}, err
	}
	person := session.UserID.String()
	if err := s.limits.count(person, 1); err != nil {
		return Session{}, err
	}
	// Two tabs share the cookie. After somebody else has signed in in one, the other still shows the first person.
	if page := r.Header.Get(personHeader); page != "" && page != person {
		return Session{}, Fault{Code: NotSignedIn}
	}
	return session, nil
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
	forwarded := strings.Join(r.Header.Values("X-Forwarded-For"), ",")
	if forwarded != "" && !s.trusted(at) {
		s.strangeProxy.Do(func() {
			s.Log.Warn("a request names another address as its origin, but does not come from a proxy in TASKPRO_TRUSTED_PROXIES. If you use a proxy, add it: otherwise all people share one limit")
		})
	}
	for _, before := range slices.Backward(strings.Split(forwarded, ",")) {
		named, err := parseAddress(strings.TrimSpace(before))
		if err != nil || !s.trusted(at) {
			break
		}
		at = named.Unmap().WithZone("")
	}
	return at
}

func (s *Server) trusted(at netip.Addr) bool {
	return slices.ContainsFunc(s.Proxies, func(p netip.Prefix) bool { return p.Contains(at) })
}

// parseAddress also takes an address with a port, which some proxies send.
func parseAddress(text string) (netip.Addr, error) {
	if withPort, err := netip.ParseAddrPort(text); err == nil {
		return withPort.Addr(), nil
	}
	return netip.ParseAddr(strings.Trim(text, "[]"))
}

// limits counts requests minute by minute. It is empty after a restart; the limits on guessing are in the database.
type limits struct {
	mutex  sync.Mutex
	end    time.Time
	counts map[string]int
	inside map[string]int // requests of a person that are in progress
	unread map[string]int // bytes of finished answers that a person has not taken yet
}

// count adds n requests and refuses them if there were too many in this minute. With 0 it only looks.
func (l *limits) count(who string, n int) error {
	l.mutex.Lock()
	defer l.mutex.Unlock()
	now := time.Now()
	if !now.Before(l.end) {
		l.end, l.counts = now.Add(time.Minute), map[string]int{}
	}
	if n > 0 {
		l.counts[who] += n
	}
	if l.counts[who] > perMinute {
		return Fault{Code: TooManyRequests, RetryAfter: l.end.Sub(now)}
	}
	return nil
}

func (l *limits) enter(person string) bool {
	l.mutex.Lock()
	defer l.mutex.Unlock()
	if l.inside[person] == maxPerPerson || l.unread[person] > maxUnread {
		return false
	}
	if l.inside == nil {
		l.inside = map[string]int{}
	}
	l.inside[person]++
	return true
}

func (l *limits) leave(person string) {
	l.mutex.Lock()
	defer l.mutex.Unlock()
	if l.inside[person]--; l.inside[person] == 0 {
		delete(l.inside, person)
	}
}

// wait notes how many bytes of answers begin to wait for a person. With fewer than 0, they do no longer.
func (l *limits) wait(person string, bytes int) {
	l.mutex.Lock()
	defer l.mutex.Unlock()
	if l.unread == nil {
		l.unread = map[string]int{}
	}
	if l.unread[person] += bytes; l.unread[person] == 0 {
		delete(l.unread, person)
	}
}
