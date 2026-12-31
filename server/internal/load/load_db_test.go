package load

import (
	"bufio"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"math/rand/v2"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// TestLoad fills one installation, because that takes longest, and does everything with it.
func TestLoad(t *testing.T) {
	i := install(t)
	i.frequentQueries()
	i.surplus()
	i.work()
}

// The people at work: with an open page, which gets every change. Persons from 204 on are guests.
const (
	atWork       = 100
	perSecond    = 30
	atMost       = 100
	changeEvery  = 15 // requests; so there are two changes a second
	mostWrite    = 300 * time.Millisecond
	mostLate     = 2 * time.Second
	apart        = time.Second            // between two questions of one page for changes
	spread       = 250 * time.Millisecond // so that not all pages ask in the same moment
	settled      = 10 * time.Minute       // then the memory of the server may not grow any more
	mostGrowth   = 1.25
	betweenLooks = 5 * time.Second
)

func person(n int) int {
	if n%10 == 9 {
		return 204 + n/10
	}
	return 1 + n
}

// work lets people read and change for a while. Afterwards everybody must have got every change that they may see.
func (i *installation) work() {
	ctx, stop := context.WithCancel(i.Context())
	defer stop()
	run := &shift{installation: i, start: one[int64](i, "select last_seq from workspace_counters"), confirmed: map[int64]time.Time{}, arrived: map[int64][]time.Time{}}
	run.choose()

	var pages sync.WaitGroup
	open := make([]*page, atWork)
	for n := range open {
		open[n] = &page{shift: run, person: person(n), got: map[int64]bool{}}
		open[n].last.Store(run.start)
		pages.Go(func() { open[n].live(ctx) })
	}
	for end := time.Now().Add(20 * time.Second); run.streams.Load() < atWork; time.Sleep(50 * time.Millisecond) {
		if time.Now().After(end) {
			i.Fatalf("only %d of %d streams are open", run.streams.Load(), atWork)
		}
	}
	memory, looked := i.watchMemory(ctx)
	run.at(perSecond, *length)
	usual := run.take()
	run.at(atMost, *busy)
	most := run.take()

	// Nobody works any more, so soon every page has everything, also what the jobs tell the watchers.
	var newest int64
	for end := time.Now().Add(20 * time.Second); time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
		telling := one[bool](i, "select exists (select from river.river_job where kind = 'fan_out' and state in ('available', 'pending', 'running', 'retryable', 'scheduled'))")
		newest = one[int64](i, "select last_seq from workspace_counters")
		if !telling && !slices.ContainsFunc(open, func(p *page) bool { return p.last.Load() < newest }) {
			break
		}
	}
	stop()
	pages.Wait()
	<-looked

	for _, w := range []struct {
		name string
		*done
	}{{fmt.Sprintf("%d requests a second for %v", perSecond, *length), usual}, {fmt.Sprintf("%d requests a second for %v", atMost, *busy), most}} {
		i.Logf("%s: %d reading requests: %v; %d changes: %v; %d failed", w.name, w.reads.len(), &w.reads, w.writes.len(), &w.writes, len(w.faults))
		for _, fault := range w.faults[:min(len(w.faults), 5)] {
			i.Errorf("%s: %v", w.name, fault)
		}
		if w.reads.len() == 0 || w.writes.len() == 0 {
			i.Errorf("%s: nothing was read, or nothing changed", w.name)
		}
		if isFull() && (w.reads.within(95) > mostRead || w.writes.within(95) > mostWrite) {
			i.Errorf("%s: too slow", w.name)
		}
	}
	run.everything(open, newest)

	var late times
	for seq, at := range run.confirmed {
		for _, then := range run.arrived[seq] {
			late.add(max(0, then.Sub(at)))
		}
	}
	i.Logf("a change reaches a page after it is confirmed: %v; %d questions for changes", &late, run.pulls.Load())
	if late.len() == 0 {
		i.Error("no page got a change")
	} else if isFull() && late.within(100) > mostLate {
		i.Errorf("a change came %v after it was confirmed", late.within(100))
	}
	i.Logf("what the database worked at, in seconds and times:\n%s", i.busiest(15))
	i.Logf("memory of the server in MB, every %v: %v", betweenLooks, *memory)
	if from := int(settled / betweenLooks); len(*memory) > from+12 {
		if before, after := mean((*memory)[from-6:from+6]), mean((*memory)[len(*memory)-12:]); after > before*mostGrowth {
			i.Errorf("the memory of the server still grows after %v: from %.0f to %.0f MB", settled, before, after)
		}
	}
}

func mean(all []int) float64 {
	sum := 0
	for _, n := range all {
		sum += n
	}
	return float64(sum) / float64(len(all))
}

// watchMemory writes down what the process of the server takes. The slice may be read when looked is closed.
func (i *installation) watchMemory(ctx context.Context) (all *[]int, looked chan struct{}) {
	all, looked = &[]int{}, make(chan struct{})
	go func() {
		defer close(looked)
		for ctx.Err() == nil {
			if bytes, err := i.measurement(ctx, "process_resident_memory_bytes"); err == nil {
				*all = append(*all, int(bytes/1_000_000))
			}
			pauseFor(ctx, betweenLooks)
		}
	}()
	return all, looked
}

func (i *installation) measurement(ctx context.Context, name string) (float64, error) {
	r, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+i.metrics+"/metrics", nil)
	if err != nil {
		return 0, err
	}
	answer, err := i.client.Do(r)
	if err != nil {
		return 0, err
	}
	defer answer.Body.Close()
	lines := bufio.NewScanner(answer.Body)
	for lines.Scan() {
		if value, ok := strings.CutPrefix(lines.Text(), name+" "); ok {
			return strconv.ParseFloat(value, 64)
		}
	}
	return 0, errors.Join(lines.Err(), fmt.Errorf("there is no measurement %s", name))
}

// busiest names the queries that took the most time together since the server started.
func (i *installation) busiest(most int) string {
	i.Helper()
	answer, err := i.client.Get("http://" + i.metrics + "/metrics")
	if err != nil {
		i.Fatal(err)
	}
	defer answer.Body.Close()
	type sum struct {
		name           string
		seconds, times float64
	}
	all := map[string]*sum{}
	lines := bufio.NewScanner(answer.Body)
	for lines.Scan() {
		m := queryTime.FindStringSubmatch(lines.Text())
		if m == nil {
			continue
		}
		if all[m[2]] == nil {
			all[m[2]] = &sum{name: m[2]}
		}
		value, _ := strconv.ParseFloat(m[3], 64)
		if m[1] == "sum" {
			all[m[2]].seconds += value
		} else {
			all[m[2]].times += value
		}
	}
	sorted := slices.SortedFunc(maps.Values(all), func(a, b *sum) int { return cmp.Compare(b.seconds, a.seconds) })
	var text strings.Builder
	for _, s := range sorted[:min(most, len(sorted))] {
		fmt.Fprintf(&text, "%-28s%8.1f%9.0f\n", s.name, s.seconds, s.times)
	}
	return text.String()
}

var queryTime = regexp.MustCompile(`^taskpro_db_query_seconds_(sum|count)\{.*?(?:query|name)="([^"]+)".*\} (\S+)$`)

// shift is the time in which people work, and what they did.
type shift struct {
	*installation
	start          int64 // the newest change before
	streams, pulls atomic.Int64
	tasks          []task // that nobody has changed yet, in projects in which every member may change them
	next           atomic.Int64

	mu        sync.Mutex
	now       *done
	confirmed map[int64]time.Time   // change → when whoever made it had the answer
	arrived   map[int64][]time.Time // change → when pages got it
}

type task struct{ project, id, status string } // the status in which it is not

type done struct {
	reads, writes times
	faults        []error
}

func (s *shift) fault(err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.now != nil {
		s.now.faults = append(s.now.faults, err)
	}
}

func (s *shift) take() *done {
	s.mu.Lock()
	defer s.mu.Unlock()
	d := s.now
	s.now = nil
	return d
}

func (s *shift) choose() {
	s.Helper()
	rows, err := s.conn.Query(s.Context(), `select t.project_id::text, t.id::text, (select s.id::text from statuses s where s.project_id = t.project_id and s.id <> t.status_id order by s.position limit 1) from tasks t join projects p on p.id = t.project_id
		where p.visibility = 'workspace' and t.deleted_at is null order by md5(t.id::text) limit 20000`)
	if err != nil {
		s.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var t task
		if err := rows.Scan(&t.project, &t.id, &t.status); err != nil {
			s.Fatal(err)
		}
		s.tasks = append(s.tasks, t)
	}
	if rows.Err() != nil || len(s.tasks) < 100 {
		s.Fatalf("%d tasks to work with: %v", len(s.tasks), rows.Err())
	}
}

// at sends so many requests a second for a while, whether or not the ones before have been answered, as people do.
func (s *shift) at(rate int, length time.Duration) {
	s.mu.Lock()
	s.now = &done{}
	s.mu.Unlock()
	var all sync.WaitGroup
	tick := time.NewTicker(time.Second / time.Duration(rate))
	defer tick.Stop()
	for n, end := 1, time.Now().Add(length); time.Now().Before(end); n++ {
		<-tick.C
		all.Go(func() {
			begin := time.Now()
			change := n%changeEvery == 0
			err := s.read(person(rand.N(atWork)))
			if change {
				begin = time.Now()
				err = errors.Join(err, s.change(person(rand.N(atWork/10)*10)))
			}
			took := time.Since(begin)
			s.mu.Lock()
			defer s.mu.Unlock()
			switch {
			case err != nil:
				s.now.faults = append(s.now.faults, err)
			case change:
				s.now.writes.add(took)
			default:
				s.now.reads.add(took)
			}
		})
	}
	all.Wait()
}

// read does what people do most: look at boards, lists, their work and single tasks.
func (s *shift) read(person int) error {
	t := s.tasks[rand.N(len(s.tasks))]
	if person >= 204 {
		t.project = id("project 1") // which the guests at work are in
	}
	in := fmt.Sprintf(`{"field":"project","op":"in","values":[%q]}`, t.project)
	recent := `{"field":"completed_at","op":"not_before","values":["today-13"]}`
	query := func(body string) error { return s.ask(s.Context(), person, "POST", "/tasks/query", body, nil) }
	switch n := rand.N(100); {
	case n < 25:
		return s.ask(s.Context(), person, "POST", "/tasks/board", fmt.Sprintf(`{"project_id":%q,"filter":[%s]}`, t.project, recent), nil)
	case n < 33:
		return query(fmt.Sprintf(`{"filter":[%s,%s]}`, in, recent))
	case n < 36:
		from := time.Now().AddDate(0, 0, -rand.N(30))
		return query(fmt.Sprintf(`{"filter":[%s,{"field":"due_date","op":"between","values":[%q,%q]}],"sort":[{"field":"due_date","direction":"asc"},{"field":"priority","direction":"desc"}]}`,
			in, from.Format(time.DateOnly), from.AddDate(0, 0, 41).Format(time.DateOnly)))
	case n < 38:
		return s.ask(s.Context(), person, "GET", "/notifications?unread=true", "", nil)
	case n < 40:
		return s.ask(s.Context(), person, "GET", fmt.Sprintf("/search?q=word%d", 1+rand.N(500)), "", nil)
	case n < 50:
		field := []string{"due_date", "updated_at", "created_at", "priority", "completed_at"}[rand.N(5)]
		return query(fmt.Sprintf(`{"filter":[%s],"sort":[{"field":%q,"direction":"asc"}]}`, in, field))
	case n < 60:
		return query(`{"filter":[{"field":"assignee","op":"in","values":["me"]},{"field":"status_category","op":"not_in","values":["done","cancelled"]}],"sort":[{"field":"due_date","direction":"asc"}]}`)
	case n < 65 || person >= 204:
		return s.ask(s.Context(), person, "GET", "/projects?limit=100", "", nil)
	case n < 80:
		return s.ask(s.Context(), person, "GET", "/tasks/"+t.id, "", nil)
	case n < 90:
		return s.ask(s.Context(), person, "GET", "/tasks/"+t.id+"/comments", "", nil)
	case n < 97:
		return s.ask(s.Context(), person, "GET", "/tasks/"+t.id+"/history", "", nil)
	default:
		return s.ask(s.Context(), person, "GET", "/people?limit=200", "", nil)
	}
}

// change changes a task that nobody has changed, writes a comment or makes a new task.
func (s *shift) change(person int) error {
	n := s.next.Add(1)
	t := s.tasks[int(n)%len(s.tasks)]
	var answer struct{ Seq int64 }
	var err error
	switch n % 8 {
	case 1: // Whoever watches it is told.
		err = s.ask(s.Context(), person, "PATCH", "/tasks/"+t.id, fmt.Sprintf(`{"base_version":1,"changes":{"status_id":%q}}`, t.status), &answer)
	case 0, 4:
		err = s.ask(s.Context(), person, "POST", "/tasks/"+t.id+"/comments", `{"body":"I looked at it, and *it works*."}`, nil)
	case 5:
		err = s.ask(s.Context(), person, "POST", "/tasks", fmt.Sprintf(`{"project_id":%q,"title":"Number %d"}`, t.project, n), &answer)
	default:
		err = s.ask(s.Context(), person, "PATCH", "/tasks/"+t.id, fmt.Sprintf(`{"base_version":1,"changes":{"priority":%d,"title":"Number %d"}}`, n%5, n), &answer)
	}
	if err == nil && answer.Seq > 0 {
		s.mu.Lock()
		s.confirmed[answer.Seq] = time.Now()
		s.mu.Unlock()
	}
	return err
}

// page is the web app of somebody who looks at it: a stream that says when something is new, and questions for it.
type page struct {
	*shift
	person int
	opened bool
	epoch  string
	last   atomic.Int64
	pulled time.Time
	got    map[int64]bool
}

func (p *page) live(ctx context.Context) {
	for ctx.Err() == nil {
		err := p.listen(ctx)
		if ctx.Err() == nil && !errors.Is(err, io.EOF) { // the server ends every stream after half an hour
			p.fault(fmt.Errorf("a page: %w", err))
			pauseFor(ctx, apart) // and then it tries again, as the web app does
		}
	}
}

func (p *page) listen(ctx context.Context) error {
	answer, err := p.client.Do(p.request(ctx, p.person, http.MethodGet, "/stream", ""))
	if err != nil {
		return err
	}
	defer answer.Body.Close()
	if answer.StatusCode != http.StatusOK {
		return refused{answer.StatusCode, "a stream"}
	}
	if !p.opened {
		p.opened = true
		p.streams.Add(1)
	}
	lines := bufio.NewScanner(answer.Body)
	for lines.Scan() {
		data, ok := strings.CutPrefix(lines.Text(), "data: ")
		if !ok {
			continue
		}
		var signal struct{ Seq int64 }
		if err := json.Unmarshal([]byte(data), &signal); err != nil {
			return err
		}
		if signal.Seq > p.last.Load() {
			pauseFor(ctx, max(rand.N(spread), time.Until(p.pulled.Add(apart))))
			if err := p.pull(ctx); err != nil {
				return err
			}
		}
	}
	return errors.Join(lines.Err(), io.EOF)
}

// pull gets everything after the last change.
func (p *page) pull(ctx context.Context) error {
	p.pulled = time.Now()
	for more := true; more; {
		var answer struct {
			Epoch  string
			Seq    int64
			More   bool
			Events []struct{ Seq int64 }
		}
		if err := p.ask(ctx, p.person, http.MethodGet, fmt.Sprintf("/changes?since=%d&epoch=%s", p.last.Load(), p.epoch), "", &answer); err != nil {
			return err
		}
		p.pulls.Add(1)
		now := time.Now()
		p.mu.Lock()
		for _, e := range answer.Events {
			if p.got[e.Seq] {
				p.Errorf("person %d got the change %d twice", p.person, e.Seq)
			}
			p.got[e.Seq] = true
			p.arrived[e.Seq] = append(p.arrived[e.Seq], now)
		}
		p.mu.Unlock()
		p.epoch, more = answer.Epoch, answer.More
		p.last.Store(answer.Seq)
	}
	return nil
}

// everything compares what each page got with what the database shows to its person.
func (s *shift) everything(open []*page, newest int64) {
	total := 0
	for _, p := range open {
		if p.last.Load() < newest {
			s.Errorf("the page of person %d stopped at %d of %d", p.person, p.last.Load(), newest)
		}
		tx, err := s.conn.Begin(s.Context())
		if err != nil {
			s.Fatal(err)
		}
		if _, err := tx.Exec(s.Context(), "select set_config('role', 'taskpro_app', true), set_config('app.user_id', $1, true), set_config('app.workspace_id', $2, true)",
			id(fmt.Sprintf("person %d", p.person)), id("workspace")); err != nil {
			s.Fatal(err)
		}
		var there []int64
		if err := tx.QueryRow(s.Context(), "select coalesce(array_agg(seq), '{}') from events where workspace_id = $1 and seq > $2", id("workspace"), s.start).Scan(&there); err != nil {
			s.Fatal(err)
		}
		if err := tx.Rollback(s.Context()); err != nil {
			s.Fatal(err)
		}
		missing := slices.DeleteFunc(slices.Clone(there), func(seq int64) bool { return p.got[seq] })
		if len(missing) > 0 || len(there) != len(p.got) {
			s.Errorf("person %d got %d changes and should have %d; missing: %.200s", p.person, len(p.got), len(there), fmt.Sprint(missing))
		}
		total += len(there)
	}
	s.Logf("%d changes; %d pages got all %d that they may see", newest-s.start, len(open), total)
	if newest == s.start || total == 0 {
		s.Error("nothing was there to compare")
	}
}

func pauseFor(ctx context.Context, d time.Duration) {
	select {
	case <-ctx.Done():
	case <-time.After(d):
	}
}

// times are how long things took.
type times struct {
	all    []time.Duration
	sorted bool
}

func (t *times) add(d time.Duration) { t.all, t.sorted = append(t.all, d), false }
func (t *times) len() int            { return len(t.all) }

// within is the time that so many of a hundred did not exceed.
func (t *times) within(percent int) time.Duration {
	if len(t.all) == 0 {
		return 0
	}
	if !t.sorted {
		slices.Sort(t.all)
		t.sorted = true
	}
	return t.all[min(len(t.all)-1, len(t.all)*percent/100)]
}

func (t *times) String() string {
	ms := func(percent int) float64 { return float64(t.within(percent).Microseconds()) / 1000 }
	return fmt.Sprintf("%.1f, %.1f, at most %.0f", ms(50), ms(95), ms(100))
}
