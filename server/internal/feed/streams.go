package feed

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

// How long things take. A client may be told of a change half a second late, so that a busy workspace does not make
// it ask all the time.
const (
	pause     = 500 * time.Millisecond // between two signals of a stream, and between two looks at the counters
	heartbeat = 25 * time.Second       // proxies close connections on which nothing happens
	lifetime  = 30 * time.Minute       // then the client signs in anew with a new stream
	patience  = 10 * time.Second       // for a client that does not take what is sent, and for the counters
)

// Streams tells open connections that a workspace has something new. A signal carries only a number: losing one
// loses no change.
type Streams struct {
	pool                          *pgxpool.Pool
	heartbeat, lifetime, patience time.Duration // tests shorten them
	ended                         chan struct{} // closed when Watch returns

	mu   sync.Mutex
	open map[uuid.UUID]map[*stream]struct{}
}

type stream struct {
	newest int64
	signal chan struct{} // holds one: the stream then reads the newest number
}

// NewStreams needs a pool that may read the counters of all workspaces.
func NewStreams(pool *pgxpool.Pool) *Streams {
	return &Streams{pool: pool, heartbeat: heartbeat, lifetime: lifetime, patience: patience,
		ended: make(chan struct{}), open: map[uuid.UUID]map[*stream]struct{}{}}
}

// Wake tells the streams of a workspace its newest number. It is called after the commit and does not wait.
func (s *Streams) Wake(workspace uuid.UUID, seq int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for one := range s.open[workspace] {
		if seq > one.newest {
			one.newest = seq
			select {
			case one.signal <- struct{}{}:
			default:
			}
		}
	}
}

// Watch looks for changes that other processes made, until ctx ends. Then it ends all streams, because http.Server
// would wait for them when it stops. It is called once.
func (s *Streams) Watch(ctx context.Context) {
	defer close(s.ended)
	tick := time.NewTicker(pause)
	defer tick.Stop()
	for failing := false; ; {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		err := s.look(ctx)
		if err != nil && !failing && ctx.Err() == nil {
			slog.Error("cannot look for changes", "error", err)
		}
		failing = err != nil
	}
}

func (s *Streams) look(ctx context.Context) error {
	s.mu.Lock()
	workspaces := make([]uuid.UUID, 0, len(s.open))
	for workspace := range s.open {
		workspaces = append(workspaces, workspace)
	}
	s.mu.Unlock()
	if len(workspaces) == 0 {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, s.patience)
	defer cancel()
	rows, err := s.pool.Query(ctx, "select workspace_id, last_seq from workspace_counters where workspace_id = any($1)", workspaces)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var workspace uuid.UUID
		var seq int64
		if err := rows.Scan(&workspace, &seq); err != nil {
			return err
		}
		s.Wake(workspace, seq)
	}
	return rows.Err()
}

func (s *Streams) add(workspace uuid.UUID) *stream {
	one := &stream{signal: make(chan struct{}, 1)}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.open[workspace] == nil {
		s.open[workspace] = map[*stream]struct{}{}
	}
	s.open[workspace][one] = struct{}{}
	return one
}

func (s *Streams) remove(workspace uuid.UUID, one *stream) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.open[workspace], one)
	if len(s.open[workspace]) == 0 {
		delete(s.open, workspace)
	}
}

func (s *Streams) newest(one *stream) int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return one.newest
}

// Serve keeps the connection open and sends {"seq": …} whenever there is something new, first within half a second
// after opening if the workspace has ever changed. Whether the person may see the workspace must have been checked.
func (s *Streams) Serve(w http.ResponseWriter, r *http.Request, workspace uuid.UUID) {
	one := s.add(workspace)
	defer s.remove(workspace, one)
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Accel-Buffering", "no") // nginx would collect the signals
	out := http.NewResponseController(w)
	send := func(format string, args ...any) bool {
		_ = out.SetWriteDeadline(time.Now().Add(s.patience)) // where it is not supported, the server's own limit counts
		_, err := fmt.Fprintf(w, format, args...)
		ok := err == nil && out.Flush() == nil
		_ = out.SetWriteDeadline(time.Time{}) // HTTP/2 ends a stream when the time comes, even if nothing is being sent
		return ok
	}
	beat := time.NewTicker(s.heartbeat)
	defer beat.Stop()
	end := time.NewTimer(s.lifetime)
	defer end.Stop()
	sent := int64(0)
	for ok := send(": open\n\n"); ok; {
		select {
		case <-r.Context().Done():
			return
		case <-s.ended:
			return
		case <-end.C:
			return
		case <-beat.C:
			ok = send(":\n\n")
		case <-one.signal:
			seq := s.newest(one)
			if seq == sent { // the signal came while the number before was read
				continue
			}
			sent = seq
			ok = send("data: {\"seq\": %d}\n\n", seq)
			select {
			case <-r.Context().Done():
				return
			case <-s.ended:
				return
			case <-time.After(pause):
			}
		}
	}
}
