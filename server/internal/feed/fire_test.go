package feed

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"hash/fnv"
	"io"
	"math/rand/v2"
	"net"
	"net/http"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/KevinPanchal2444/taskpro/server/internal/db"
	"github.com/KevinPanchal2444/taskpro/server/internal/db/dbtest"
)

var fire = flag.Duration("fire", 24*time.Second, "how long TestUnderFire runs. The full trial takes 30m and needs -timeout 40m")

const serverAddress = "FEED_TEST_LISTEN"

// The test program is also the server that TestUnderFire kills.
func TestMain(m *testing.M) {
	if listen := os.Getenv(serverAddress); listen != "" {
		fmt.Fprintln(os.Stderr, serve(listen, os.Getenv("FEED_TEST_DATABASE")))
		os.Exit(1)
	}
	dbtest.Main(m)
}

func serve(listen, database string) error {
	ctx := context.Background()
	app, err := open(ctx, database, "taskpro_app", 16)
	if err != nil {
		return err
	}
	own, err := connect(ctx, database)
	if err != nil {
		return err
	}
	streams := NewStreams(own)
	streams.most = 1000 // all readers are the same two people
	go streams.Watch(ctx)
	number := func(r *http.Request, name string) int64 {
		n, _ := strconv.ParseInt(r.FormValue(name), 10, 64)
		return n
	}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /change", func(w http.ResponseWriter, r *http.Request) {
		mark := number(r, "mark")
		seq, err := change(r.Context(), app, add, mark, howFor(mark))
		if err != nil {
			http.Error(w, err.Error(), http.StatusServiceUnavailable)
			return
		}
		if seq > 0 {
			streams.Wake(space, seq)
		}
	})
	mux.HandleFunc("GET /changes", func(w http.ResponseWriter, r *http.Request) {
		answer, err := since(r.Context(), app, uuid.MustParse(r.FormValue("person")), number(r, "since"))
		if err != nil {
			http.Error(w, err.Error(), http.StatusServiceUnavailable)
			return
		}
		_ = json.NewEncoder(w).Encode(answer)
	})
	mux.HandleFunc("GET /stream", func(w http.ResponseWriter, r *http.Request) { streams.Serve(w, r, space, member) })
	server := http.Server{Addr: listen, Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	return server.ListenAndServe()
}

// process is a server that is started again when it was killed.
type process struct {
	address, database string
	mu                sync.Mutex
	cmd               *exec.Cmd
	ended             chan struct{}
}

func newProcess(t *testing.T, database string) *process {
	t.Helper()
	free, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	p := &process{address: free.Addr().String(), database: database}
	_ = free.Close()
	if err := p.start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := p.kill(); err != nil {
			t.Error(err)
		}
	})
	return p
}

func (p *process) start() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.cmd = exec.Command(os.Args[0])
	p.cmd.Env = append(os.Environ(), serverAddress+"="+p.address, "FEED_TEST_DATABASE="+p.database)
	p.cmd.Stderr = os.Stderr
	if err := p.cmd.Start(); err != nil {
		return err
	}
	cmd, ended := p.cmd, make(chan struct{})
	p.ended = ended
	go func() { _ = cmd.Wait(); close(ended) }()
	return nil
}

func (p *process) kill() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	select {
	case <-p.ended:
		return errors.New("a server had ended by itself")
	default:
	}
	err := p.cmd.Process.Kill()
	<-p.ended
	return err
}

// listen hears the signals of a stream until it breaks.
func listen(ctx context.Context, client *http.Client, url string, signal func(int64) error) error {
	answer, err := get(ctx, client, url)
	if err != nil {
		return err
	}
	defer answer.Close()
	lines := bufio.NewScanner(answer)
	for lines.Scan() {
		if data, ok := strings.CutPrefix(lines.Text(), "data: "); ok {
			var s struct{ Seq int64 }
			if err := json.Unmarshal([]byte(data), &s); err != nil {
				return err
			}
			if err := signal(s.Seq); err != nil {
				return err
			}
		}
	}
	return errors.Join(lines.Err(), io.EOF)
}

func get(ctx context.Context, client *http.Client, url string) (io.ReadCloser, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	answer, err := client.Do(request)
	if err != nil {
		return nil, err
	}
	if answer.StatusCode != http.StatusOK {
		_ = answer.Body.Close()
		return nil, fmt.Errorf("answer %d", answer.StatusCode)
	}
	return answer.Body, nil
}

// reader follows the rules for clients: fetch after a signal and a short random pause, come back after a break.
type reader struct {
	person uuid.UUID
	server *process
	client *http.Client
	trial  *trial
	last   atomic.Int64
	events int64
	sum    uint64 // over every number with its mark, in the order of arrival
}

func (r *reader) run(ctx context.Context) {
	for wait := 5 * time.Second; ctx.Err() == nil; wait = min(2*wait, 30*time.Second) {
		started := time.Now()
		_ = listen(ctx, r.client, "http://"+r.server.address+"/stream", func(seq int64) error {
			if seq <= r.last.Load() {
				return nil
			}
			pauseFor(ctx, rand.N(spread))
			return r.fetch(ctx)
		})
		if time.Since(started) > time.Second {
			wait = 5 * time.Second
		}
		pauseFor(ctx, rand.N(wait))
	}
}

// spread is how long clients wait at most after a signal, so that they do not all ask in the same moment.
const spread = 250 * time.Millisecond

func pauseFor(ctx context.Context, d time.Duration) {
	select {
	case <-ctx.Done():
	case <-time.After(d):
	}
}

func (r *reader) fetch(ctx context.Context) error {
	for more := true; more; {
		last := r.last.Load()
		body, err := get(ctx, r.client, fmt.Sprintf("http://%s/changes?person=%s&since=%d", r.server.address, r.person, last))
		if err != nil {
			return err
		}
		var answer Changes
		err = json.NewDecoder(body).Decode(&answer)
		_ = body.Close()
		if err != nil {
			return err
		}
		now := time.Now()
		for _, e := range answer.Events {
			if e.Seq <= last || r.person == member && e.Seq != last+1 {
				r.trial.fault("after number %d a reader got %d", last, e.Seq)
			}
			last = e.Seq
			mark := markOf(e.Data)
			r.sum = sum(r.sum, e.Seq, mark)
			r.events++
			r.trial.arrived(mark, now)
		}
		if answer.Seq < last || r.person == member && answer.Seq != last {
			r.trial.fault("the answer up to %d says it goes on after %d", last, answer.Seq)
		}
		r.last.Store(answer.Seq)
		more = answer.More
	}
	return nil
}

func sum(before uint64, seq, mark int64) uint64 {
	h := fnv.New64a()
	_, _ = fmt.Fprint(h, before, seq, mark)
	return h.Sum64()
}

// trial keeps the books: what was sent, what was confirmed, and how long it took to arrive.
type trial struct {
	*testing.T
	faults    atomic.Int64
	marks     atomic.Int64
	confirmed []atomic.Int64 // when the writer got its answer, in microseconds since the start; 0 if never
	started   time.Time
	mu        sync.Mutex
	breaks    []time.Duration
	calm, all times
}

func (t *trial) fault(format string, args ...any) {
	if t.faults.Add(1) <= 20 {
		t.Errorf(format, args...)
	}
}

// times counts waiting times in steps of 10 ms.
type times [6000]atomic.Int64

func (t *times) add(d time.Duration) { t[min(max(0, int(d/(10*time.Millisecond))), len(t)-1)].Add(1) }

func (t *times) total() (n int64) {
	for i := range t {
		n += t[i].Load()
	}
	return n
}

// within says how long it took for this many of 100.
func (t *times) within(percent int64) time.Duration {
	total, seen := t.total(), int64(0)
	for i := range t {
		if seen += t[i].Load(); seen*100 >= total*percent {
			return time.Duration(i+1) * 10 * time.Millisecond
		}
	}
	return 0 // cannot happen
}

func (t *times) String() string {
	return fmt.Sprintf("half %v, 95 of 100 %v, 99 of 100 %v, of %d", t.within(50), t.within(95), t.within(99), t.total())
}

// arrived is told of every event that a reader gets.
func (t *trial) arrived(mark int64, now time.Time) {
	at := t.confirmed[mark].Load()
	if at == 0 {
		return // the writer has no answer yet, or never got one
	}
	confirmed := time.Duration(at) * time.Microsecond
	took := now.Sub(t.started) - confirmed
	t.all.add(took)
	t.mu.Lock()
	defer t.mu.Unlock()
	for _, b := range t.breaks {
		if confirmed > b-time.Second && confirmed < b+20*time.Second {
			return
		}
	}
	t.calm.add(took)
}

// Writers and readers go on while servers and the database are killed. Afterwards every reader must have got exactly
// what the database holds, and the database exactly what was confirmed.
func TestUnderFire(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("needs a database")
	}
	postgres := dbtest.Lasting(t)
	database := postgres.New(t, "fire", db.Migrations())
	fill(t, database)
	if err := db.SetPasswords(t.Context(), database, secretKey); err != nil {
		t.Fatal(err)
	}
	servers := []*process{newProcess(t, database), newProcess(t, database)}
	run := &trial{T: t, confirmed: make([]atomic.Int64, 5_000_000), started: time.Now()}
	client := &http.Client{Transport: &http.Transport{MaxIdleConnsPerHost: 300}}

	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	var reading sync.WaitGroup
	readers := make([]*reader, 100)
	for i := range readers {
		readers[i] = &reader{person: member, server: servers[i%2], client: client, trial: run}
		if i%10 == 9 {
			readers[i].person = guest
		}
		reading.Go(func() { readers[i].run(ctx) })
	}

	// Six rounds: 8, 32 and 64 writers, first all at one server, then at both.
	length := *fire / 6
	full := *fire >= 10*time.Minute // shorter ones say little about speed, because most of the time is near a break
	kills, restarts := 0, 0
	for round := range 6 {
		writers := []int{8, 32, 64}[round%3]
		end := time.Now().Add(length)
		first := run.marks.Load()
		var writing sync.WaitGroup
		for i := range writers {
			server := servers[0]
			if round >= 3 {
				server = servers[i%2]
			}
			writing.Go(func() {
				for time.Now().Before(end) && int(run.marks.Load()) < len(run.confirmed)-100 {
					if !run.write(client, server) {
						time.Sleep(200 * time.Millisecond)
					}
				}
			})
		}
		disturb := func(at time.Duration, do func() error) {
			writing.Go(func() {
				time.Sleep(time.Until(end.Add(at - length)))
				run.mu.Lock()
				run.breaks = append(run.breaks, time.Since(run.started))
				run.mu.Unlock()
				if err := do(); err != nil {
					t.Error(err)
				}
			})
		}
		again := func(p *process) func() error {
			return func() error { return errors.Join(p.kill(), p.start()) }
		}
		disturb(length*2/10, again(servers[round%2]))
		kills++
		if round < 4 {
			disturb(length*5/10, again(servers[(round+1)%2]))
			kills++
		}
		if round%2 == 1 {
			disturb(length*7/10, func() error { return postgres.Restart(round != 3) })
			restarts++
		}
		writing.Wait()
		confirmed := 0
		for mark := first; mark < run.marks.Load(); mark++ {
			if run.confirmed[mark+1].Load() > 0 && howFor(mark+1) != "take back" {
				confirmed++
			}
		}
		rate := float64(confirmed) / length.Seconds()
		t.Logf("%2d writers at %d server(s): %.0f confirmed changes a second, breaks included", writers, 1+round/3, rate)
		if confirmed == 0 || full && rate < 100 {
			t.Error("too few")
		}
	}
	run.finish(database, readers)
	stop()
	reading.Wait()
	t.Logf("%d servers killed, the database restarted %d times", kills, restarts)
	t.Logf("from the confirmation to the reader, without the 20 s after a break: %v", &run.calm)
	t.Logf("with everything: %v", &run.all)
	if full && run.calm.within(95) > time.Second {
		t.Error("too slow")
	}
}

// write sends one change and notes whether it was confirmed.
func (t *trial) write(client *http.Client, server *process) bool {
	mark := t.marks.Add(1)
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, fmt.Sprintf("http://%s/change?mark=%d", server.address, mark), nil)
	if err != nil {
		t.fault("%v", err)
		return false
	}
	answer, err := client.Do(request)
	if err != nil {
		return false
	}
	_, _ = io.Copy(io.Discard, answer.Body)
	_ = answer.Body.Close()
	if answer.StatusCode != http.StatusOK {
		return false
	}
	t.confirmed[mark].Store(time.Since(t.started).Microseconds())
	return true
}

func (t *trial) finish(database string, readers []*reader) {
	conn := dbtest.Connect(t.T, database)
	rows, _ := conn.Query(t.Context(), "select seq, (data->>'mark')::bigint, project_id = $1 from events order by seq", shown)
	type entry struct {
		Seq, Mark int64
		Shown     bool
	}
	entries, err := pgx.CollectRows(rows, pgx.RowToStructByPos[entry])
	if err != nil {
		t.Fatal(err)
	}
	var sums [2]uint64
	var counts [2]int64
	saved := make([]bool, len(t.confirmed))
	for i, e := range entries {
		if e.Seq != int64(i+1) {
			t.fault("the database has number %d in place %d", e.Seq, i+1)
		}
		if saved[e.Mark] || howFor(e.Mark) == "take back" {
			t.fault("change %d is saved twice, or was taken back", e.Mark)
		}
		saved[e.Mark] = true
		sums[0], counts[0] = sum(sums[0], e.Seq, e.Mark), counts[0]+1
		if e.Shown {
			sums[1], counts[1] = sum(sums[1], e.Seq, e.Mark), counts[1]+1
		}
	}
	unsure := 0
	for mark := int64(1); mark <= t.marks.Load(); mark++ {
		switch confirmed := t.confirmed[mark].Load() > 0; {
		case confirmed && !saved[mark] && howFor(mark) != "take back":
			t.fault("change %d was confirmed and is lost", mark)
		case !confirmed && saved[mark]:
			unsure++
		}
	}
	last := int64(len(entries))
	for i, r := range readers {
		for wait := 0; r.last.Load() < last; wait++ {
			if wait > 900 {
				t.Fatalf("reader %d stands at %d of %d", i, r.last.Load(), last)
			}
			time.Sleep(100 * time.Millisecond)
		}
	}
	for i, r := range readers {
		who := 0
		if r.person == guest {
			who = 1
		}
		if r.sum != sums[who] || r.events != counts[who] {
			t.fault("reader %d got %d events, %d expected, or others", i, r.events, counts[who])
		}
	}
	t.Logf("%d changes, %d of them saved although the writer got no answer", last, unsure)
}
