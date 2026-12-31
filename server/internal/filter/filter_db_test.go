package filter

import (
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/KevinPanchal2444/taskpro/server/internal/db"
	"github.com/KevinPanchal2444/taskpro/server/internal/db/dbtest"
)

func TestMain(m *testing.M) { dbtest.Main(m) }

// task is a line of filters.json. Ids are short names there, and dbtest.ID(name) in the database.
type task struct {
	ID, Project, Status, Type, Title, Description string
	Category                                      string `json:"status_category"`
	Priority                                      int
	Assignee, Parent                              *string
	Author                                        string `json:"created_by"`
	Labels                                        []string
	Start                                         *string    `json:"start_date"`
	Due                                           *string    `json:"due_date"`
	Created                                       time.Time  `json:"created_at"`
	Updated                                       time.Time  `json:"updated_at"`
	Completed                                     *time.Time `json:"completed_at"`
}

type sample struct {
	Name    string
	Filter  []Condition
	Matches []string
	At      string
}

type samples struct {
	Me       string
	Now      time.Time
	Timezone string
	Tasks    []task
	Cases    []sample
	Refused  []sample
}

func load(t *testing.T) (s samples, reader Reader) {
	t.Helper()
	text, err := os.ReadFile("../../../testdata/filters.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(text, &s); err != nil || len(s.Cases) < 40 || len(s.Refused) < 15 {
		t.Fatal(len(s.Cases), len(s.Refused), err)
	}
	zone, err := time.LoadLocation(s.Timezone)
	if err != nil {
		t.Fatal(err)
	}
	return s, Reader{ID: uuid.MustParse(dbtest.ID(s.Me)), Now: s.Now.In(zone)}
}

// matches is the reference: what a filter means, written as simply as possible and without the database.
func matches(filter []Condition, t task, me string, now time.Time) bool {
	for _, c := range filter {
		values := make([]string, len(c.Values))
		for i, v := range c.Values {
			if values[i] = fmt.Sprint(v); values[i] == "me" {
				values[i] = me
			}
		}
		one := func(value *string) bool {
			switch c.Op {
			case "empty":
				return value == nil
			case "not_empty":
				return value != nil
			case "in":
				return value != nil && slices.Contains(values, *value)
			}
			return value == nil || !slices.Contains(values, *value)
		}
		local := func(at *time.Time) *string {
			if at == nil {
				return nil
			}
			day := at.In(now.Location()).Format(time.DateOnly)
			return &day
		}
		day := func(value *string) bool {
			if value == nil && c.Op == "not_before" {
				return true
			}
			if value == nil || c.Op == "empty" || c.Op == "not_empty" {
				return (value == nil) == (c.Op == "empty")
			}
			var at []string
			for _, v := range values {
				d, _ := dayOf(v, now)
				at = append(at, d.Format(time.DateOnly))
			}
			switch c.Op {
			case "before":
				return *value < at[0]
			case "not_before":
				return *value >= at[0]
			case "after":
				return *value > at[0]
			case "on":
				return *value == at[0]
			}
			return at[0] <= *value && *value <= at[1]
		}
		number := func(n int) *string { return new(fmt.Sprint(n)) }
		label := func() bool {
			has := 0
			slices.Sort(values)
			wanted := slices.Compact(values)
			for _, l := range wanted {
				if slices.Contains(t.Labels, l) {
					has++
				}
			}
			return map[string]bool{"any_of": has > 0, "all_of": has == len(wanted), "none_of": has == 0, "empty": len(t.Labels) == 0, "not_empty": len(t.Labels) > 0}[c.Op]
		}
		words := func() bool {
			return !slices.ContainsFunc(strings.Fields(strings.ToLower(values[0])), func(w string) bool {
				return !strings.Contains(strings.ToLower(t.Title), w) && !strings.Contains(strings.ToLower(t.Description), w)
			})
		}
		ok := map[string]func() bool{
			"project": func() bool { return one(&t.Project) }, "status": func() bool { return one(&t.Status) }, "status_category": func() bool { return one(&t.Category) },
			"type": func() bool { return one(&t.Type) }, "priority": func() bool { return one(number(t.Priority)) }, "assignee": func() bool { return one(t.Assignee) },
			"created_by": func() bool { return one(&t.Author) }, "parent": func() bool { return one(t.Parent) }, "label": label, "text": words,
			"start_date": func() bool { return day(t.Start) }, "due_date": func() bool { return day(t.Due) }, "created_at": func() bool { return day(local(&t.Created)) },
			"updated_at": func() bool { return day(local(&t.Updated)) }, "completed_at": func() bool { return day(local(t.Completed)) },
		}[c.Field]()
		if !ok {
			return false
		}
	}
	return true
}

// inDatabase gives the conditions with the ids of the database instead of the short names.
func inDatabase(filter []Condition) []Condition {
	out := slices.Clone(filter)
	for i, c := range out {
		if !slices.Contains([]string{"project", "status", "type", "assignee", "created_by", "label", "parent"}, c.Field) {
			continue
		}
		out[i].Values = nil
		for _, v := range c.Values {
			if s, ok := v.(string); ok && s != "me" {
				v = dbtest.ID(s)
			}
			out[i].Values = append(out[i].Values, v)
		}
	}
	return out
}

// space puts these tasks into a workspace in which the reader sees everything.
func space(t *testing.T, name string, tasks []task) (*db.DB, *pgx.Conn, db.Who) {
	t.Helper()
	d, admin := dbtest.Open(t, name)
	conn := dbtest.Connect(t, admin)
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := conn.Exec(t.Context(), sql, args...); err != nil {
			t.Fatal(sql, err)
		}
	}
	id := dbtest.ID
	exec("insert into workspaces (id, name, slug) values ($1, 'One', 'one')", id("one"))
	exec("insert into workspace_counters (workspace_id) values ($1)", id("one"))
	for _, who := range []string{"me", "ann", "bob"} {
		exec("insert into auth.users (id, email, name) values ($1, $2 || '@x.test', $2)", id(who), who)
		exec("insert into workspace_members (workspace_id, user_id, role) values ($1, $2, 'owner')", id("one"), id(who))
	}
	for _, label := range []string{"red", "blue", "green"} {
		exec("insert into labels (id, workspace_id, name, color) values ($1, $2, $3, 'red')", id(label), id("one"), label)
	}
	for _, kind := range []string{"task", "bug"} {
		exec("insert into task_types (id, workspace_id, name, icon, color, position) values ($1, $2, $3, 'check', 'red', 1)", id(kind), id("one"), kind)
	}
	for _, x := range tasks {
		exec("insert into projects (id, workspace_id, key, name, created_by) values ($1, $2, upper($3), $3, $4) on conflict do nothing", id(x.Project), id("one"), x.Project, id("me"))
		exec("insert into statuses (id, workspace_id, project_id, name, category, color, position) values ($1, $2, $3, $4, $5, 'red', 1) on conflict do nothing", id(x.Status), id("one"), id(x.Project), x.Status, x.Category)
	}
	exec("alter table tasks disable trigger user") // it would set the times
	named := func(name *string) any {
		if name == nil {
			return nil
		}
		return id(*name)
	}
	for i, x := range tasks {
		exec(`insert into tasks (id, workspace_id, project_id, number, type_id, status_id, parent_id, title, description, priority, assignee_id, start_date, due_date, rank, created_by, created_at, updated_at, completed_at)
			values ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12::text::date, $13::text::date, $14, $15, $16, $17, $18)`,
			id(x.ID), id("one"), id(x.Project), i+1, id(x.Type), id(x.Status), named(x.Parent), x.Title, x.Description, x.Priority, named(x.Assignee), x.Start, x.Due, fmt.Sprintf("V%03d1", i), id(x.Author), x.Created, x.Updated, x.Completed)
		for _, label := range x.Labels {
			exec("insert into task_labels (workspace_id, project_id, task_id, label_id) values ($1, $2, $3, $4)", id("one"), id(x.Project), id(x.ID), id(label))
		}
	}
	exec("alter table tasks enable trigger user")
	return d, conn, db.Who{User: uuid.MustParse(id("me")), Workspace: uuid.MustParse(id("one"))}
}

func TestSamples(t *testing.T) {
	s, reader := load(t)
	d, _, who := space(t, "filter_samples", s.Tasks)
	names := map[uuid.UUID]string{}
	for _, x := range s.Tasks {
		names[uuid.MustParse(dbtest.ID(x.ID))] = x.ID
	}
	err := d.Read(t.Context(), who, func(tx *db.Tx) error {
		for _, c := range s.Cases {
			var simple []string
			for _, x := range s.Tasks {
				if matches(c.Filter, x, s.Me, reader.Now) {
					simple = append(simple, x.ID)
				}
			}
			if !slices.Equal(simple, c.Matches) && len(simple)+len(c.Matches) > 0 {
				t.Errorf("%s: the reference says %q, the sample %q", c.Name, simple, c.Matches)
			}
			page, err := List(t.Context(), tx, inDatabase(c.Filter), []Sort{{"key", "asc"}}, reader, 200, "")
			if err != nil {
				t.Errorf("%s: %v", c.Name, err)
				return err
			}
			var got []string
			for _, id := range page.IDs {
				got = append(got, names[id])
			}
			if !slices.Equal(got, simple) {
				t.Errorf("%s: %q, want %q", c.Name, got, simple)
			}
			if n, err := Count(t.Context(), tx, inDatabase(c.Filter), reader); err != nil || n != len(simple) {
				t.Errorf("%s: counted %d, want %d %v", c.Name, n, len(simple), err)
			}
		}
		for _, c := range s.Refused {
			_, err := List(t.Context(), tx, inDatabase(c.Filter), nil, reader, 200, "")
			if wrong, ok := errors.AsType[Invalid](err); !ok || wrong.At != c.At {
				t.Errorf("%s: %v, want a fault at %s", c.Name, err, c.At)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// Filters and orders at random. Each one is refused, or gives the tasks of the reference, in its order, page after page.
// TASKPRO_FILTER_TIME=1h makes it longer.
func TestRandomFilters(t *testing.T) {
	long := 5 * time.Second
	if s := os.Getenv("TASKPRO_FILTER_TIME"); s != "" {
		var err error
		if long, err = time.ParseDuration(s); err != nil {
			t.Fatal(err)
		}
	}
	s, reader := load(t)
	seed := uint64(time.Now().UnixNano())
	t.Logf("seed %d", seed)
	r := rand.New(rand.NewPCG(seed, 1))
	pick := func(of ...string) string { return of[r.IntN(len(of))] }
	maybe := func(of ...string) *string {
		if r.IntN(3) == 0 {
			return nil
		}
		return new(pick(of...))
	}
	dates := []string{"2027-02-28", "2027-03-01", "2027-03-07", "2027-03-08", "2027-03-10", "2027-03-11", "2027-03-12", "2027-03-18"}
	var tasks []task
	for i := range 120 {
		project := pick("shop", "yard")
		category := pick("todo", "done", "backlog")
		x := task{ID: fmt.Sprint("t", i), Project: project, Status: project + category, Category: category, Type: pick("task", "bug"), Priority: r.IntN(5), Author: pick("me", "ann", "bob"),
			Title: pick("Pump", "Door", "pump door", "100%"), Description: pick("", "Door", "a_b"), Assignee: maybe("me", "ann", "bob"), Start: maybe(dates[:4]...), Due: maybe(dates[4:]...),
			Created: s.Now.Add(-time.Duration(r.IntN(14*24)) * time.Hour), Updated: s.Now.Add(-time.Duration(r.IntN(5*24)) * time.Hour)}
		if category == "done" {
			x.Completed = new(x.Updated)
		}
		for _, l := range []string{"red", "blue", "green"} {
			if r.IntN(2) == 0 {
				x.Labels = append(x.Labels, l)
			}
		}
		if i > 0 && tasks[i/2].Project == project {
			x.Parent = &tasks[i/2].ID
		}
		tasks = append(tasks, x)
	}
	d, _, who := space(t, "filter_random", tasks)
	byID := map[uuid.UUID]int{}
	for i, x := range tasks {
		byID[uuid.MustParse(dbtest.ID(x.ID))] = i
	}
	names := append(slices.Collect(func(yield func(string) bool) {
		for name := range fields {
			if !yield(name) {
				return
			}
		}
	}), "nonsense")
	slices.Sort(names) // so that the seed gives the same again
	some := map[string][]any{
		"project": {"shop", "yard"}, "status": {"shoptodo", "yarddone", "shopdone"}, "type": {"task", "bug"}, "assignee": {"me", "ann", "bob"}, "created_by": {"me", "ann"},
		"label": {"red", "blue", "green"}, "parent": {"t1", "t2", "t3"}, "priority": {0.0, 1.0, 2.0, 3.0, 4.0, 9.0}, "status_category": {"todo", "done", "backlog", "open"},
		"text": {"pump", "DOOR", "100% a_b", "%", "'"}, "": {"today", "today-3", "today+7", "week_start", "month_start", "2027-03-08", "never", "0001-01-01", "9999-12-31"},
	}
	ops := []string{"in", "not_in", "empty", "not_empty", "any_of", "all_of", "none_of", "before", "not_before", "after", "on", "between", "contains", "is"}
	fitting := map[kind][]string{ids: ops[:4], people: ops[:4], category: ops[:2], number: ops[:2], labels: ops[2:7], days: append(slices.Clone(ops[2:4]), ops[7:11]...), moments: append(slices.Clone(ops[7:9]), "between"), text: ops[11:12]}
	random := func() (filter []Condition, sort []Sort) {
		for range r.IntN(4) {
			c := Condition{Field: pick(names...), Op: pick(ops...)}
			if f, ok := fields[c.Field]; ok && r.IntN(8) > 0 {
				c.Op = pick(fitting[f.kind]...)
			}
			values := some[c.Field]
			if values == nil {
				values = some[""]
			}
			n := 1 + r.IntN(3)
			switch c.Op {
			case "empty", "not_empty":
				n = 0
			case "before", "not_before", "after", "on", "contains":
				n = 1
			case "between":
				n = 2
			}
			for range n {
				c.Values = append(c.Values, values[r.IntN(len(values))])
			}
			filter = append(filter, c)
		}
		for range r.IntN(3) {
			sort = append(sort, Sort{pick("rank", "key", "priority", "start_date", "due_date", "created_at", "updated_at", "completed_at"), pick("asc", "desc")})
		}
		return filter, sort
	}
	tried, refused, found := 0, 0, 0
	for start := time.Now(); time.Since(start) < long; tried++ {
		filter, sort := random()
		text := fmt.Sprint(filter, sort)
		err := d.Read(t.Context(), who, func(tx *db.Tx) error {
			whole, err := List(t.Context(), tx, inDatabase(filter), sort, reader, 200, "")
			if err != nil {
				return err
			}
			var got, want []int
			for _, id := range whole.IDs {
				got = append(got, byID[id])
			}
			for i, x := range tasks {
				if matches(filter, x, s.Me, reader.Now) {
					want = append(want, i)
				}
			}
			slices.SortFunc(want, func(a, b int) int { return compare(tasks, sort, filter, a, b) })
			if !slices.Equal(got, want) {
				t.Errorf("%s: %v, want %v", text, got, want)
			}
			found += len(got)
			size, cursor := 1+r.IntN(40), ""
			var pages []uuid.UUID
			for {
				page, err := List(t.Context(), tx, inDatabase(filter), sort, reader, size, cursor)
				if err != nil {
					return err
				}
				pages = append(pages, page.IDs...)
				if cursor = page.Next; cursor == "" {
					break
				}
			}
			if !slices.Equal(pages, whole.IDs) {
				t.Errorf("%s in pages of %d: %d tasks, want %d", text, size, len(pages), len(whole.IDs))
			}
			return nil
		})
		if _, ok := errors.AsType[Invalid](err); ok {
			refused++
		} else if err != nil {
			t.Fatalf("%s: %v", text, err)
		}
		if t.Failed() {
			t.FailNow()
		}
	}
	t.Logf("%d filters, %d refused, %d tasks found", tried, refused, found)
	if refused == tried || found == 0 {
		t.Error("nothing was tried")
	}
}

// compare is the reference for the order.
func compare(tasks []task, sort []Sort, filter []Condition, a, b int) int {
	if len(sort) == 0 {
		sort = []Sort{{"updated_at", "desc"}}
		if one, _ := project(filter); one != "" {
			sort = []Sort{{"rank", "asc"}}
		}
	}
	moment := func(at *time.Time) *string {
		if at == nil {
			return nil
		}
		return new(at.UTC().Format("2006-01-02T15:04:05.000000"))
	}
	value := func(i int, field string) *string {
		x := tasks[i]
		switch field {
		case "rank":
			return new(fmt.Sprintf("%03d", i))
		case "key":
			return new(fmt.Sprintf("%s-%03d", x.Project, i))
		case "priority":
			return new(fmt.Sprint(x.Priority))
		case "start_date":
			return x.Start
		case "due_date":
			return x.Due
		case "created_at":
			return moment(&x.Created)
		case "updated_at":
			return moment(&x.Updated)
		}
		return moment(x.Completed)
	}
	for _, s := range sort {
		x, y := value(a, s.Field), value(b, s.Field)
		switch {
		case x == nil && y == nil:
			continue
		case x == nil:
			return 1
		case y == nil:
			return -1
		}
		if c := strings.Compare(*x, *y); c != 0 {
			if s.Direction == "desc" {
				return -c
			}
			return c
		}
	}
	return strings.Compare(dbtest.ID(tasks[a].ID), dbtest.ID(tasks[b].ID))
}

func TestCursors(t *testing.T) {
	s, reader := load(t)
	d, _, who := space(t, "filter_cursors", s.Tasks)
	if err := d.Read(t.Context(), who, func(tx *db.Tx) error {
		first, err := List(t.Context(), tx, nil, []Sort{{"due_date", "asc"}}, reader, 2, "")
		if err != nil || first.Next == "" {
			t.Fatal(first, err)
		}
		text := func(o string, values ...*string) string { return cursor{o, values}.String() }
		id := new(uuid.NewString())
		for name, c := range map[string]struct {
			cursor string
			sort   []Sort
		}{
			"no cursor":                {"!", nil},
			"no JSON":                  {"bm9wZQ", nil},
			"of another order":         {first.Next, []Sort{{"due_date", "desc"}}},
			"too short":                {text("due_date asc,", id), []Sort{{"due_date", "asc"}}},
			"no day":                   {text("due_date asc,", new("2027-02-30"), id), []Sort{{"due_date", "asc"}}},
			"no id":                    {text("due_date asc,", nil, new("1")), []Sort{{"due_date", "asc"}}},
			"empty, where nothing is":  {text("priority asc,", nil, id), []Sort{{"priority", "asc"}}},
			"a number that is too big": {text("priority asc,", new("99999999999"), id), []Sort{{"priority", "asc"}}},
			"SQL":                      {text("priority asc,", new("1; drop table tasks"), id), []Sort{{"priority", "asc"}}},
			"no moment":                {text("created_at asc,", new("now"), id), []Sort{{"created_at", "asc"}}},
			"a zero byte":              {text("key asc,", new("a\x00"), new("1"), id), []Sort{{"key", "asc"}}},
		} {
			_, err := List(t.Context(), tx, nil, c.sort, reader, 2, c.cursor)
			if wrong, ok := errors.AsType[Invalid](err); !ok || wrong.At != "cursor" {
				t.Errorf("%s: %v", name, err)
			}
		}
		for at, sort := range map[string][]Sort{"sort[0].field": {{"title", "asc"}}, "sort[1].field": {{"key", "asc"}, {"key", "desc"}}, "sort[0].direction": {{"key", "up"}},
			"sort": {{"key", "asc"}, {"priority", "asc"}, {"due_date", "asc"}, {"created_at", "asc"}}} {
			_, err := List(t.Context(), tx, nil, sort, reader, 2, "")
			if wrong, ok := errors.AsType[Invalid](err); !ok || wrong.At != at {
				t.Errorf("%v: %v, want a fault at %s", sort, err, at)
			}
		}
		if _, err := List(t.Context(), tx, nil, []Sort{{"rank", "asc"}}, reader, 2, ""); err == nil {
			t.Error("a manual order of several projects")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

// One statement writes many tasks at the same moment, and two of them a few microseconds apart.
func TestCursorsBetweenMilliseconds(t *testing.T) {
	s, reader := load(t)
	d, conn, who := space(t, "filter_moments", s.Tasks)
	for _, sql := range []string{"alter table tasks disable trigger user", "update tasks set updated_at = '2027-03-01T10:00:00.123Z'::timestamptz + number % 4 * interval '1 microsecond'"} {
		if _, err := conn.Exec(t.Context(), sql); err != nil {
			t.Fatal(err)
		}
	}
	if err := d.Read(t.Context(), who, func(tx *db.Tx) error {
		for _, direction := range []string{"asc", "desc"} {
			seen, cursor := map[uuid.UUID]bool{}, ""
			for {
				page, err := List(t.Context(), tx, nil, []Sort{{"updated_at", direction}}, reader, 2, cursor)
				if err != nil {
					return err
				}
				for _, id := range page.IDs {
					if seen[id] {
						t.Fatalf("%s: a task comes twice", direction)
					}
					seen[id] = true
				}
				if cursor = page.Next; cursor == "" {
					break
				}
			}
			if len(seen) != len(s.Tasks) {
				t.Errorf("%s: %d tasks, want %d", direction, len(seen), len(s.Tasks))
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}
