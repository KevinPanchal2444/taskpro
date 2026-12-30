package http

import (
	"context"
	"io"
	"net/http"
	"sync"
	"time"

	"github.com/KevinPanchal2444/taskpro/server/internal/identity"
)

const (
	maxTransfers     = 40               // uploads and downloads in progress, for the whole server
	maxTransfersOf   = 3                // and for one person. More of them wait
	transferPatience = 30 * time.Second // for a place, and for the next bytes of somebody slow
)

// transfers counts uploads and downloads. They may take long, so they get no place among the other requests.
type transfers struct {
	mutex   sync.Mutex
	inside  int
	of      map[string]int
	waiting map[string]int
	freed   chan struct{} // closed when somebody leaves; nil if nobody waits
}

// enter waits for a place, because a page asks for all its pictures at once.
func (t *transfers) enter(ctx context.Context, person string) error {
	ctx, cancel := context.WithTimeout(ctx, transferPatience)
	defer cancel()
	t.mutex.Lock()
	defer t.mutex.Unlock()
	if t.of == nil {
		t.of, t.waiting = map[string]int{}, map[string]int{}
	}
	if t.waiting[person] >= maxPerPerson {
		return Fault{Code: Busy}
	}
	for t.inside >= maxTransfers || t.of[person] >= maxTransfersOf {
		if t.freed == nil {
			t.freed = make(chan struct{})
		}
		freed := t.freed
		t.waiting[person]++
		t.mutex.Unlock()
		select {
		case <-freed:
		case <-ctx.Done():
		}
		t.mutex.Lock()
		if t.waiting[person]--; t.waiting[person] == 0 {
			delete(t.waiting, person)
		}
		if ctx.Err() != nil {
			return Fault{Code: Busy}
		}
	}
	t.inside++
	t.of[person]++
	return nil
}

func (t *transfers) leave(person string) {
	t.mutex.Lock()
	defer t.mutex.Unlock()
	t.inside--
	if t.of[person]--; t.of[person] == 0 {
		delete(t.of, person)
	}
	if t.freed != nil {
		close(t.freed)
		t.freed = nil
	}
}

// admitTransfer checks who sends a request, and calls next with a place for an upload or a download. next may take as long
// as bytes keep coming.
func (s *Server) admitTransfer(r *http.Request, next func() error) error {
	token, failures, err := s.tokenOf(r, identity.Network(s.client(r)))
	if err != nil {
		return err
	}
	session, err := func() (Session, error) {
		select {
		case s.places <- struct{}{}:
			defer func() { <-s.places }()
			return s.sessionOf(r, token, failures)
		default:
			return Session{}, Fault{Code: Busy}
		}
	}()
	if err != nil {
		return err
	}
	answerOf(r.Context()).session = session
	person := session.UserID.String()
	if err := s.transfers.enter(r.Context(), person); err != nil {
		return err
	}
	defer s.transfers.leave(person)
	return next()
}

// steady lets a transfer take as long as it needs, but ends it when nothing has moved for a while.
type steady struct {
	http.ResponseWriter
	body io.Reader
}

func (s steady) Read(b []byte) (int, error) {
	if err := http.NewResponseController(s.ResponseWriter).SetReadDeadline(time.Now().Add(transferPatience)); err != nil {
		return 0, err
	}
	return s.body.Read(b)
}

func (s steady) Write(b []byte) (int, error) {
	if err := http.NewResponseController(s.ResponseWriter).SetWriteDeadline(time.Now().Add(transferPatience)); err != nil {
		return 0, err
	}
	return s.ResponseWriter.Write(b)
}

func (s steady) Unwrap() http.ResponseWriter { return s.ResponseWriter }
