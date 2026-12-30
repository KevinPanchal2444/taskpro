package http

import (
	"context"
	"errors"
	"io"
	"net/http"
	"sync"
	"time"

	"github.com/KevinPanchal2444/taskpro/server/internal/identity"
)

const (
	maxTransfersOf   = 3                // uploads and downloads of one person in progress
	transferPatience = 30 * time.Second // for a place, and for the next bytes of somebody slow
	leastSpeed       = 8 << 10          // bytes in a second, on average
)

// queue lets only so many of something run at once, and lets the others wait. Uploads and downloads have one, because they
// may take long and get no place among the other requests. Searches have one, because they weigh much.
type queue struct {
	most, mostOf, mayWait int // for the whole server, for one person, and how many more of that person

	mutex   sync.Mutex
	inside  int
	of      map[string]int
	waiting map[string]int
	freed   chan struct{} // closed when somebody leaves; nil if nobody waits
}

// enter waits for a place, because a page asks for all its pictures at once.
func (t *queue) enter(ctx context.Context, person string) error {
	ctx, cancel := context.WithTimeout(ctx, transferPatience)
	defer cancel()
	t.mutex.Lock()
	defer t.mutex.Unlock()
	if t.of == nil {
		t.of, t.waiting = map[string]int{}, map[string]int{}
	}
	if t.waiting[person] >= t.mayWait {
		return Fault{Code: Busy}
	}
	for t.inside >= t.most || t.of[person] >= t.mostOf {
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

func (t *queue) leave(person string) {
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

// steady lets a transfer take as long as it needs, but ends it when nothing has moved for a while, or almost nothing.
type steady struct {
	http.ResponseWriter
	body  io.Reader // nil for a download
	begun time.Time
	moved int64
}

func newSteady(w http.ResponseWriter, body io.Reader) *steady {
	return &steady{ResponseWriter: w, body: body, begun: time.Now()}
}

// goOn ends a transfer that is so slow that it only keeps its place from others.
func (s *steady) goOn() {
	if took := time.Since(s.begun); took > answerTime && float64(s.moved) < took.Seconds()*leastSpeed {
		panic(http.ErrAbortHandler)
	}
}

func (s *steady) Read(b []byte) (int, error) {
	s.goOn()
	connection, now := http.NewResponseController(s.ResponseWriter), time.Now()
	// The answer has its time from the last byte on. Otherwise it would have run out during the upload.
	if err := errors.Join(connection.SetReadDeadline(now.Add(transferPatience)), connection.SetWriteDeadline(now.Add(answerTime))); err != nil {
		return 0, err
	}
	n, err := s.body.Read(b)
	s.moved += int64(n)
	if errors.Is(err, io.EOF) {
		// net/http reads on, to see whether the client is still there, and would take the end of the time for its leaving.
		if fault := connection.SetReadDeadline(time.Time{}); fault != nil {
			return n, fault
		}
	}
	return n, err
}

func (s *steady) Write(b []byte) (int, error) {
	if s.body == nil {
		s.goOn()
	}
	if err := http.NewResponseController(s.ResponseWriter).SetWriteDeadline(time.Now().Add(transferPatience)); err != nil {
		return 0, err
	}
	n, err := s.ResponseWriter.Write(b)
	s.moved += int64(n)
	return n, err
}

func (s *steady) Unwrap() http.ResponseWriter { return s.ResponseWriter }
