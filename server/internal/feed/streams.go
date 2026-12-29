package feed

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"

	"github.com/KevinPanchal2444/taskpro/server/internal/db"
	"github.com/KevinPanchal2444/taskpro/server/internal/db/gen"
)

// How long things take. A client may be told of a change half a second late, so that a busy workspace does not make
// it ask all the time.
const (
	pause     = 500 * time.Millisecond // between two signals of a stream, and between two looks at the counters
	heartbeat = 25 * time.Second       // proxies close connections on which nothing happens
	lifetime  = 30 * time.Minute       // then the client signs in anew with a new stream
	patience  = 10 * time.Second       // for a client that does not take what is sent, and for the counters
	mostOpen  = 10                     // by one person, such as tabs
)

var (
	streamsOpen = promauto.NewGauge(prometheus.GaugeOpts{Name: "taskpro_streams_open", Help: "Open live connections."})
	feedDelay   = promauto.NewGauge(prometheus.GaugeOpts{Name: "taskpro_feed_delay_seconds",
		Help: "How long a change made by another process can have waited until the streams heard of it. Usually half a second."})
)

// Streams tells open connections that a workspace has something new. A signal carries only a number: losing one
// loses no change.
type Streams struct {
	db                            *db.DB
	heartbeat, lifetime, patience time.Duration // tests shorten them
	most                          int           // open connections of one person
	ended                         chan struct{} // closed when Watch returns

	mu   sync.Mutex
	open map[uuid.UUID]map[*stream]struct{}
	of   map[uuid.UUID]int // how many each person has open
}

type stream struct {
	person  uuid.UUID
	newest  int64
	checked int64         // the number at which the person was last seen to belong to the workspace
	signal  chan struct{} // holds one: the stream then reads the newest number
	gone    chan struct{} // closed when the person no longer belongs to the workspace
}

func NewStreams(database *db.DB) *Streams {
	return &Streams{db: database, heartbeat: heartbeat, lifetime: lifetime, patience: patience, most: mostOpen,
		ended: make(chan struct{}), open: map[uuid.UUID]map[*stream]struct{}{}, of: map[uuid.UUID]int{}}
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
	seen := time.Now() // everything before it has been told
	for failing := false; ; {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		start := time.Now()
		err := s.look(ctx)
		feedDelay.Set(time.Since(seen).Seconds())
		if err == nil {
			seen = start
		}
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
	var counters []gen.WorkspaceCounter
	// This role may read the counters of all workspaces.
	err := s.db.AuthQuery(ctx, func(q *gen.Queries) (err error) {
		counters, err = q.NewestNumbers(ctx, workspaces)
		return err
	})
	for _, counter := range counters {
		s.Wake(counter.WorkspaceID, counter.LastSeq)
	}
	if err != nil {
		return err
	}
	return s.endOfTheGone(ctx, counters)
}

// endOfTheGone ends the streams of those who have been removed, or whose workspace has been deleted. Both have an event,
// so only workspaces with a new number are asked about.
func (s *Streams) endOfTheGone(ctx context.Context, counters []gen.WorkspaceCounter) error {
	var ask gen.StillThereParams
	s.mu.Lock()
	for _, counter := range counters {
		for one := range s.open[counter.WorkspaceID] {
			if one.checked < counter.LastSeq {
				ask.Workspaces, ask.People = append(ask.Workspaces, counter.WorkspaceID), append(ask.People, one.person)
			}
		}
	}
	s.mu.Unlock()
	if len(ask.People) == 0 {
		return nil
	}
	var there []gen.StillThereRow
	if err := s.db.AuthQuery(ctx, func(q *gen.Queries) (err error) {
		there, err = q.StillThere(ctx, ask)
		return err
	}); err != nil {
		return err
	}
	asked, stay := map[gen.StillThereRow]bool{}, map[gen.StillThereRow]bool{}
	for i, person := range ask.People {
		asked[gen.StillThereRow{WorkspaceID: ask.Workspaces[i], UserID: person}] = true
	}
	for _, r := range there {
		stay[r] = true
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, counter := range counters {
		for one := range s.open[counter.WorkspaceID] {
			who := gen.StillThereRow{WorkspaceID: counter.WorkspaceID, UserID: one.person}
			switch {
			case stay[who]:
				one.checked = counter.LastSeq
			case asked[who] && one.checked < counter.LastSeq: // not one that was opened meanwhile
				close(one.gone)
				delete(s.open[counter.WorkspaceID], one) // it can take a while to end, and must not be closed again
			}
		}
	}
	return nil
}

// add gives back nil if this person has too many open.
func (s *Streams) add(workspace, person uuid.UUID) *stream {
	one := &stream{person: person, signal: make(chan struct{}, 1), gone: make(chan struct{})}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.of[person] == s.most {
		return nil
	}
	s.of[person]++
	if s.open[workspace] == nil {
		s.open[workspace] = map[*stream]struct{}{}
	}
	s.open[workspace][one] = struct{}{}
	streamsOpen.Inc()
	return one
}

func (s *Streams) remove(workspace uuid.UUID, one *stream) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.open[workspace], one)
	if s.of[one.person]--; s.of[one.person] == 0 {
		delete(s.of, one.person)
	}
	streamsOpen.Dec()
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
// after opening if the workspace has ever changed. Whether the person may see the workspace must have been checked. It
// answers false, and has sent nothing, if this person has too many open.
func (s *Streams) Serve(w http.ResponseWriter, r *http.Request, workspace, person uuid.UUID) bool {
	one := s.add(workspace, person)
	if one == nil {
		return false
	}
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
			return true
		case <-one.gone:
			return true
		case <-s.ended:
			return true
		case <-end.C:
			return true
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
				return true
			case <-one.gone:
				return true
			case <-s.ended:
				return true
			case <-time.After(pause):
			}
		}
	}
	return true
}
