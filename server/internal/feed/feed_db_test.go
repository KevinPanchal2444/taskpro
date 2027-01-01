package feed

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"math/rand/v2"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/prometheus/client_golang/prometheus/promhttp"

	"github.com/KevinPanchal2444/taskpro/server/internal/db"
	"github.com/KevinPanchal2444/taskpro/server/internal/db/dbtest"
	"github.com/KevinPanchal2444/taskpro/server/internal/db/gen"
)

// The made-up workspace: a member who sees both projects, a guest who sees only the first, and 100 tasks in each.
var (
	space  = uuid.MustParse("00000000-0000-0000-0000-000000000001")
	member = uuid.MustParse("00000000-0000-0000-0000-000000000002")
	guest  = uuid.MustParse("00000000-0000-0000-0000-000000000003")
	shown  = uuid.MustParse("00000000-0000-0000-0000-000000000004")
	hidden = uuid.MustParse("00000000-0000-0000-0000-000000000005")
)

func fill(t *testing.T, url string) {
	t.Helper()
	sql := strings.NewReplacer("$space", quote(space), "$member", quote(member), "$guest", quote(guest), "$shown", quote(shown), "$hidden", quote(hidden)).Replace(`
		insert into auth.users (id, email, name) values ($member, 'm@x.test', 'M'), ($guest, 'g@x.test', 'G');
		insert into workspaces (id, name, slug) values ($space, 'One', 'one');
		insert into workspace_counters (workspace_id) values ($space);
		insert into workspace_members (workspace_id, user_id, role) values ($space, $member, 'owner'), ($space, $guest, 'guest');
		insert into projects (id, workspace_id, key, name, visibility, created_by) values
			($shown, $space, 'AA', 'Shown', 'private', $member), ($hidden, $space, 'BB', 'Hidden', 'private', $member);
		insert into project_members (workspace_id, project_id, user_id, role) values
			($space, $shown, $member, 'manager'), ($space, $hidden, $member, 'manager'), ($space, $shown, $guest, 'viewer');
		insert into statuses (workspace_id, project_id, name, category, color, position) select workspace_id, id, 'To do', 'todo', 'gray', 1 from projects;
		insert into task_types (workspace_id, name, icon, color, position) values ($space, 'Task', 'task', 'gray', 1);
		insert into tasks (workspace_id, project_id, number, type_id, status_id, title, rank, created_by)
			select s.workspace_id, s.project_id, n, y.id, s.id, 't', 'V', $member from statuses s, task_types y, generate_series(1, 100) n`)
	if _, err := dbtest.Connect(t, url).PgConn().Exec(context.Background(), sql).ReadAll(); err != nil {
		t.Fatal(err)
	}
}

func quote(id uuid.UUID) string { return "'" + id.String() + "'" }

func open(ctx context.Context, url, role string, size int) (*pgxpool.Pool, error) {
	config, err := pgxpool.ParseConfig(url)
	if err != nil {
		return nil, err
	}
	config.ConnConfig.RuntimeParams["role"] = role
	// Taking a role this way does not bring its time limits along. These are the ones that the server sets.
	config.ConnConfig.RuntimeParams["statement_timeout"] = "15s"
	config.ConnConfig.RuntimeParams["lock_timeout"] = "5s"
	config.ConnConfig.RuntimeParams["idle_in_transaction_session_timeout"] = "30s"
	config.MaxConns = int32(size)
	return pgxpool.NewWithConfig(ctx, config)
}

var secretKey = []byte("0123456789abcdef0123456789abcdef")

// connect does what the server does. The address must have no name in it.
func connect(ctx context.Context, address string) (*db.DB, error) {
	u, err := url.Parse(address)
	if err != nil {
		return nil, err
	}
	u.User = nil
	return db.Open(ctx, u.String(), secretKey)
}

func appPool(t *testing.T, url string) *pgxpool.Pool {
	t.Helper()
	pool, err := open(t.Context(), url, "taskpro_app", 16)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	return pool
}

// begin opens a transaction for a person, as every request will.
func begin(ctx context.Context, pool *pgxpool.Pool, person uuid.UUID) (pgx.Tx, error) {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	_, err = tx.Exec(ctx, "select set_config('app.user_id', $1, true), set_config('app.workspace_id', $2, true)", person.String(), space.String())
	if err != nil {
		_ = tx.Rollback(ctx)
		return nil, err
	}
	return tx, nil
}

// add is insert without what it says about webhooks.
func add(ctx context.Context, tx gen.DBTX, workspace uuid.UUID, events ...row) (int64, error) {
	seq, _, err := insert(ctx, tx, workspace, events...)
	return seq, err
}

// writer writes an event; the tests that damage a rule bring their own.
type writer func(context.Context, gen.DBTX, uuid.UUID, ...row) (int64, error)

// change edits a random task and writes its event last. mark tells the events apart.
func change(ctx context.Context, pool *pgxpool.Pool, add writer, mark int64, how string) (int64, error) {
	tx, err := begin(ctx, pool, member)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()
	project := shown
	if mark%3 == 0 {
		project = hidden
	}
	var task uuid.UUID
	var version int32
	err = tx.QueryRow(ctx, "update tasks set title = $1 where project_id = $2 and number = $3 returning id, version",
		fmt.Sprint("title ", mark), project, 1+rand.IntN(100)).Scan(&task, &version)
	if err != nil {
		return 0, err
	}
	if how == "wait" {
		time.Sleep(time.Duration(rand.IntN(20)) * time.Millisecond)
	}
	seq, err := add(ctx, tx, space, row{Kind: "task.updated", Audience: "project", ProjectID: &project, TaskID: &task, Version: &version,
		Via: "web", Data: map[string]int64{"mark": mark}})
	if err != nil {
		return 0, err
	}
	switch how {
	case "hold":
		time.Sleep(time.Duration(rand.IntN(20)) * time.Millisecond)
	case "take back":
		return 0, tx.Rollback(ctx)
	}
	return seq, tx.Commit(ctx)
}

// howFor makes one of twenty changes wait before its number, one hold its number, and one be taken back.
func howFor(mark int64) string {
	switch mark % 20 {
	case 7:
		return "wait"
	case 11:
		return "hold"
	case 13:
		return "take back"
	}
	return ""
}

func since(ctx context.Context, pool *pgxpool.Pool, person uuid.UUID, last int64) (Changes, error) {
	tx, err := begin(ctx, pool, person)
	if err != nil {
		return Changes{}, err
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()
	return Since(ctx, tx, space, last, math.MaxInt64)
}

// follow lets 16 writers change tasks while three readers fetch without a break, and answers what they missed.
func follow(t *testing.T, name string, add writer, fetch func(context.Context, *pgxpool.Pool, uuid.UUID, int64) (Changes, error)) (faults []string) {
	t.Helper()
	url := dbtest.New(t, name, db.Migrations())
	fill(t, url)
	writing := appPool(t, url)
	reading := appPool(t, url)
	const changes = 1200
	ctx := t.Context()
	var writers, readers sync.WaitGroup
	done := make(chan struct{})
	marks := make(chan int64, changes)
	for mark := range int64(changes) {
		marks <- mark
	}
	close(marks)
	for range 16 {
		writers.Go(func() {
			for mark := range marks {
				if _, err := change(ctx, writing, add, mark, howFor(mark)); err != nil {
					t.Errorf("change %d: %v", mark, err)
				}
			}
		})
	}
	got := make([][]int64, 3)
	for i := range got {
		person := member
		if i == 2 {
			person = guest
		}
		readers.Go(func() {
			for last, ending := int64(0), false; ; {
				answer, err := fetch(ctx, reading, person, last)
				if err != nil {
					t.Error(err)
					return
				}
				for _, e := range answer.Events {
					got[i] = append(got[i], e.Seq)
				}
				if ending && !answer.More {
					return
				}
				last = answer.Seq
				select {
				case <-done:
					ending = true // once more, for what came with the last commit
				default:
				}
			}
		})
	}
	writers.Wait()
	close(done)
	readers.Wait()
	conn := dbtest.Connect(t, url)
	for i, numbers := range got {
		sql := "select seq from events order by seq"
		if i == 2 {
			sql = "select seq from events where project_id = '" + shown.String() + "' order by seq"
		}
		rows, _ := conn.Query(ctx, sql)
		want, err := pgx.CollectRows(rows, pgx.RowTo[int64])
		if err != nil {
			t.Fatal(err)
		}
		if fmt.Sprint(numbers) != fmt.Sprint(want) {
			faults = append(faults, fmt.Sprintf("reader %d got %d events of %d, or in another order", i, len(numbers), len(want)))
		}
		if i == 0 && (len(want) != changes*19/20 || want[len(want)-1] != int64(len(want))) {
			t.Errorf("%d events with the highest number %d; %d expected, without a gap", len(want), want[len(want)-1], changes*19/20)
		}
	}
	return faults
}

func TestNobodyMissesAChange(t *testing.T) {
	t.Parallel()
	for _, fault := range follow(t, "feed", add, since) {
		t.Error(fault)
	}
}

// The test above must notice the two mistakes that are easy to make.
func TestMissedChangesAreNoticed(t *testing.T) {
	t.Parallel()
	t.Run("the number does not wait for the commit", func(t *testing.T) {
		t.Parallel()
		var last int64
		var mu sync.Mutex
		early := func(ctx context.Context, tx gen.DBTX, workspace uuid.UUID, events ...row) (int64, error) {
			data, _ := json.Marshal(events[0].Data)
			mu.Lock()
			if howFor(markOf(data)) != "take back" { // so that only the order is wrong
				last++
			}
			seq := last
			mu.Unlock()
			if howFor(markOf(data)) == "take back" {
				return 0, nil
			}
			_, err := tx.Exec(ctx, `insert into events (workspace_id, seq, kind, audience, project_id, actor_id, via, data)
				values ($1, $2, 'task.updated', 'project', $3, app.user_id(), 'web', $4)`, workspace, seq, events[0].ProjectID, data)
			if err == nil {
				_, err = tx.Exec(ctx, "select pg_sleep(0.002)")
			}
			return seq, err
		}
		newest := func(ctx context.Context, pool *pgxpool.Pool, person uuid.UUID, last int64) (Changes, error) {
			answer, err := since(ctx, pool, person, last)
			if n := len(answer.Events); err == nil && n > 0 {
				answer.Seq = answer.Events[n-1].Seq
			} else {
				answer.Seq = last
			}
			return answer, err
		}
		if len(follow(t, "feed_early", early, newest)) == 0 {
			t.Error("not noticed")
		}
	})
	t.Run("the newest number is read after the events", func(t *testing.T) {
		t.Parallel()
		twice := func(ctx context.Context, pool *pgxpool.Pool, person uuid.UUID, last int64) (Changes, error) {
			answer, err := since(ctx, pool, person, last)
			if err != nil || answer.More {
				return answer, err
			}
			later, err := since(ctx, pool, person, answer.Seq)
			answer.Seq = later.Seq
			return answer, err
		}
		if len(follow(t, "feed_twice", add, twice)) == 0 {
			t.Error("not noticed")
		}
	})
}

func markOf(data json.RawMessage) int64 {
	var d struct{ Mark int64 }
	if err := json.Unmarshal(data, &d); err != nil {
		panic(err)
	}
	return d.Mark
}

// explained lets PostgreSQL say how it ran a query, instead of answering it.
type explained struct {
	gen.DBTX
	plan string
}

func (e *explained) Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error) {
	rows, err := e.DBTX.Query(ctx, "explain (analyze, costs off, timing off) "+sql, args...)
	if err != nil {
		return nil, err
	}
	lines, err := pgx.CollectRows(rows, pgx.RowTo[string])
	e.plan = strings.Join(lines, "\n")
	return nil, errors.Join(err, errPlan)
}

var errPlan = errors.New("only the plan")

// Whoever is too far behind loads everything again, so the events are not even looked at.
func TestTooFarBehind(t *testing.T) {
	t.Parallel()
	url := dbtest.New(t, "feed_behind", db.Migrations())
	fill(t, url)
	if _, err := dbtest.Connect(t, url).Exec(t.Context(), `with c as (update workspace_counters set last_seq = 2001)
		insert into events (workspace_id, seq, kind, audience, project_id, via) select id, n, 'task.updated', 'project', '`+hidden.String()+`', 'web' from workspaces, generate_series(1, 2001) n`); err != nil {
		t.Fatal(err)
	}
	tx, err := begin(t.Context(), appPool(t, url), guest)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(t.Context())) }() // otherwise closing the pool waits for ever after a fault
	for last, reads := range map[int64]bool{0: false, 1: true} {
		e := &explained{DBTX: tx}
		if _, err := Since(t.Context(), e, space, last, 2000); !errors.Is(err, errPlan) {
			t.Fatal(err)
		}
		events := regexp.MustCompile(`(?m)Scan.* on events.*$`).FindString(e.plan)
		if events == "" || strings.Contains(events, "never executed") == reads {
			t.Errorf("after number %d of 2001: the events are read: want %t\n%s", last, reads, e.plan)
		}
	}
	if changes, err := Since(t.Context(), tx, space, 0, 2000); err != nil || changes.Newest != 2001 {
		t.Errorf("the newest number must come in any case: %+v %v", changes, err)
	}
}

// Several events of one change keep their order, and a long way back comes in parts.
func TestManyEvents(t *testing.T) {
	t.Parallel()
	url := dbtest.New(t, "feed_many", db.Migrations())
	fill(t, url)
	app := appPool(t, url)
	ctx := t.Context()
	tx, err := begin(ctx, app, member)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }() // otherwise closing the pool waits for ever after a fault
	var events []row
	for i := range MaxEvents + 1 {
		project := shown
		if i == MaxEvents {
			project = hidden
		}
		events = append(events, row{Kind: "task.updated", Audience: "project", ProjectID: &project, Via: "web", Data: map[string]int{"mark": i}})
	}
	if seq, err := add(ctx, tx, space, events...); err != nil || seq != MaxEvents+1 {
		t.Fatal(seq, err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name         string
		person       uuid.UUID
		since        int64
		events       int
		first, after int64
		more         bool
	}{
		{"first part", member, 0, MaxEvents, 1, MaxEvents, true},
		{"rest", member, MaxEvents, 1, MaxEvents + 1, MaxEvents + 1, false},
		{"nothing new", member, MaxEvents + 1, 0, 0, MaxEvents + 1, false},
		{"a guest goes past what is hidden", guest, MaxEvents, 0, 0, MaxEvents + 1, false},
	} {
		got, err := since(ctx, app, c.person, c.since)
		if err != nil {
			t.Fatal(err)
		}
		if len(got.Events) != c.events || got.Seq != c.after || got.More != c.more {
			t.Errorf("%s: %d events, goes on after %d, more %t", c.name, len(got.Events), got.Seq, got.More)
		}
		for i, e := range got.Events {
			if want := c.first + int64(i); e.Seq != want || markOf(e.Data) != want-1 {
				t.Fatalf("%s: number %d with mark %d in the place of %d", c.name, e.Seq, markOf(e.Data), want)
			}
		}
	}
}

// Events without content, and those that only one person or only administrators may see.
func TestKindsOfEvents(t *testing.T) {
	t.Parallel()
	url := dbtest.New(t, "feed_kinds", db.Migrations())
	fill(t, url)
	app := appPool(t, url)
	ctx := t.Context()
	tx, err := begin(ctx, app, member)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }() // otherwise closing the pool waits for ever after a fault
	invitation := uuid.New()
	address := netip.MustParseAddr("2001:db8::1")
	seq, err := add(ctx, tx, space,
		row{Kind: "access.changed", Audience: "person", PersonID: &guest, Via: "web", IP: &address},
		row{Kind: "invitation.created", Audience: "admins", SubjectID: &invitation, Audit: true, Via: "web", IP: &address, Data: map[string]string{"role": "member"}})
	if err != nil || seq != 2 {
		t.Fatal(seq, err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	var addresses string
	if err := dbtest.Connect(t, url).QueryRow(ctx, `select string_agg(kind || ' ' || coalesce(host(ip), 'none'), ', ' order by seq) from events`).Scan(&addresses); err != nil {
		t.Fatal(err)
	}
	if want := "access.changed none, invitation.created 2001:db8::1"; addresses != want { // only the audit log keeps them
		t.Errorf("addresses: got %s, want %s", addresses, want)
	}
	for person, want := range map[uuid.UUID]string{
		guest:  `access.changed ` + guest.String() + ` <nil> {}`,
		member: `invitation.created <nil> ` + invitation.String() + ` {"role": "member"}`,
	} {
		got, err := since(ctx, app, person, 0)
		if err != nil || len(got.Events) != 1 || got.Seq != 2 {
			t.Fatal(got, err)
		}
		e := got.Events[0]
		if e.At.Location() != time.UTC {
			t.Errorf("the time is not in UTC like that of tasks, but %s", e.At)
		}
		if text := fmt.Sprintf("%s %v %v %s", e.Kind, e.PersonID, e.SubjectID, e.Data); text != want {
			t.Errorf("got %s, want %s", text, want)
		}
	}
	// Sign-in and jobs write events too, without a person or a chosen workspace.
	for i, role := range []string{"taskpro_auth", "taskpro_worker"} {
		pool, err := open(ctx, url, role, 1)
		if err != nil {
			t.Fatal(err)
		}
		defer pool.Close()
		if err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
			seq, err := add(ctx, tx, space, row{Kind: "member.joined", Audience: "members", Via: "system"})
			if want := int64(3 + i); err == nil && seq != want {
				t.Errorf("%s wrote number %d, not %d", role, seq, want)
			}
			return err
		}); err != nil {
			t.Errorf("%s: %v", role, err)
		}
	}
	// A person who does not belong here must not be told that there is nothing new.
	if got, err := since(ctx, app, uuid.New(), 0); !errors.Is(err, pgx.ErrNoRows) {
		t.Error(got, err)
	}
}

// A stream hears of changes in its own process at once and of others soon, but not more often than allowed.
func TestStreams(t *testing.T) {
	t.Parallel()
	url := dbtest.New(t, "feed_streams", db.Migrations())
	fill(t, url)
	app := appPool(t, url)
	if err := db.SetPasswords(t.Context(), url, secretKey); err != nil {
		t.Fatal(err)
	}
	database, err := connect(t.Context(), url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(database.Close)
	streams := NewStreams(database)
	go streams.Watch(t.Context())
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { streams.Serve(w, r, space, member) }))
	defer server.Close()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	signals := make(chan int64, 100)
	go func() {
		_ = listen(ctx, http.DefaultClient, server.URL, func(seq int64) error { signals <- seq; return nil })
	}()

	next := func(want int64, within time.Duration) {
		t.Helper()
		select {
		case seq := <-signals:
			if seq != want {
				t.Errorf("signal %d, want %d", seq, want)
			}
		case <-time.After(within):
			t.Fatalf("no signal for %d within %v", want, within)
		}
	}
	write := func(mark int64) int64 {
		seq, err := change(ctx, app, add, mark, "")
		if err != nil {
			t.Fatal(err)
		}
		return seq
	}
	next(write(1), 5*time.Second) // nobody calls Wake: as if another process had written it
	time.Sleep(2 * pause)
	started := time.Now()
	for i := range int64(50) {
		streams.Wake(space, 100+i)
	}
	seen, last := 0, int64(0)
	for quiet := false; !quiet; {
		select {
		case last = <-signals:
			if d := time.Since(started); seen == 0 && d > pause {
				t.Errorf("the first signal took %v", d)
			}
			seen++
		case <-time.After(3 * pause):
			quiet = true
		}
	}
	if last != 149 || seen > 2 { // two, if the first one left before the last call
		t.Errorf("%d signals, the last with %d", seen, last)
	}
	cancel()
	for wait := 0; ; wait++ {
		streams.mu.Lock()
		left := len(streams.open)
		streams.mu.Unlock()
		if left == 0 {
			break
		}
		if wait > 100 {
			t.Fatal("a closed connection is still in the list")
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// A quiet stream stays open longer than one write may take, ends in order after its time, and does not hold up a stop.
func TestQuietStream(t *testing.T) {
	t.Parallel()
	for _, version := range []int{1, 2} {
		t.Run(fmt.Sprint("HTTP/", version), func(t *testing.T) {
			t.Parallel()
			streams := NewStreams(nil) // no stream is open when Watch looks, so it asks no database
			streams.patience, streams.heartbeat, streams.lifetime = 200*time.Millisecond, 500*time.Millisecond, 1800*time.Millisecond
			server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { streams.Serve(w, r, space, member) }))
			server.EnableHTTP2 = version == 2
			server.StartTLS()
			defer server.Close()
			open := func() io.ReadCloser {
				answer, err := server.Client().Get(server.URL)
				if err != nil {
					t.Fatal(err)
				}
				if answer.ProtoMajor != version {
					t.Fatal(answer.Proto)
				}
				return answer.Body
			}

			body := open()
			text, err := io.ReadAll(body)
			_ = body.Close()
			if beats := strings.Count(string(text), "\n:\n"); beats != 3 || err != nil {
				t.Errorf("%d heartbeats, then %v", beats, err)
			}

			streams.lifetime = time.Hour
			body = open()
			defer body.Close()
			ended, end := context.WithCancel(t.Context())
			end()
			streams.Watch(ended)
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			if err := server.Config.Shutdown(ctx); err != nil {
				t.Errorf("the server did not stop: %v", err)
			}
		})
	}
}

// Without the database the delay grows; with it, it stays at the pause.
func TestDelayIsMeasured(t *testing.T) {
	database, _ := dbtest.Open(t, "feed_delay")
	streams := NewStreams(database)
	measured := func(name string) (value float64) {
		w := httptest.NewRecorder()
		promhttp.Handler().ServeHTTP(w, httptest.NewRequest("GET", "/metrics", nil))
		_, rest, _ := strings.Cut(w.Body.String(), "\n"+name+" ")
		if _, err := fmt.Sscan(rest, &value); err != nil {
			t.Fatal(name, err)
		}
		return value
	}
	open := measured("taskpro_streams_open")
	one := streams.add(space, member)
	if now := measured("taskpro_streams_open"); now != open+1 {
		t.Errorf("%v streams, not %v", now, open+1)
	}
	ctx, stop := context.WithCancel(t.Context())
	go streams.Watch(ctx)
	time.Sleep(3 * pause)
	if delay := measured("taskpro_feed_delay_seconds"); delay < 0.3 || delay > 1.4 {
		t.Errorf("%v seconds with a database", delay)
	}
	database.Close()
	time.Sleep(5 * pause)
	if delay := measured("taskpro_feed_delay_seconds"); delay < 1.6 {
		t.Errorf("%v seconds after 2.5 without a database", delay)
	}
	stop()
	<-streams.ended
	streams.remove(space, one)
	if now := measured("taskpro_streams_open"); now != open {
		t.Errorf("%v streams, not %v", now, open)
	}
}

// The connection of somebody who was removed can take seconds to end, and the workspace goes on changing.
func TestStreamOfTheGoneEndsOnce(t *testing.T) {
	t.Parallel()
	url := dbtest.New(t, "feed_gone", db.Migrations())
	fill(t, url)
	if err := db.SetPasswords(t.Context(), url, secretKey); err != nil {
		t.Fatal(err)
	}
	database, err := connect(t.Context(), url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(database.Close)
	streams, conn := NewStreams(database), dbtest.Connect(t, url)
	left, stays := streams.add(space, guest), streams.add(space, member)
	if _, err := conn.Exec(t.Context(), "update workspace_members set removed_at = now() where user_id = $1", guest); err != nil {
		t.Fatal(err)
	}
	for range 3 {
		if _, err := conn.Exec(t.Context(), "update workspace_counters set last_seq = last_seq + 1"); err != nil {
			t.Fatal(err)
		}
		if err := streams.look(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	select {
	case <-left.gone:
	default:
		t.Error("the stream of the one who left goes on")
	}
	select {
	case <-stays.gone:
		t.Error("the stream of the other one has ended")
	default:
	}
	streams.remove(space, left)
	streams.remove(space, stays)
}
