package http

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/KevinPanchal2444/taskpro/server/internal/db/dbtest"
)

type listed struct {
	Items []shown
	Next  *string `json:"next_cursor"`
	Count *int
}

func listOf(t *testing.T, b *browser, body string) (l listed) {
	t.Helper()
	if err := json.Unmarshal(b.want("POST", inside+dbtest.One+"/tasks/query", body, 200, "").Body.Bytes(), &l); err != nil {
		t.Fatal(err)
	}
	return l
}

func TestListOfTasks(t *testing.T) {
	as, conn := world(t, "http_task_lists")
	titles := func(who, body string) string {
		var all []string
		for _, s := range listOf(t, as(who), body).Items {
			all = append(all, strings.TrimPrefix(s.Title, "secret plan "))
		}
		slices.Sort(all)
		return strings.Join(all, " ")
	}
	in := func(projects ...string) string {
		var ids []string
		for _, p := range projects {
			ids = append(ids, `"`+dbtest.ID(p)+`"`)
		}
		return `{"filter":[{"field":"project","op":"in","values":[` + strings.Join(ids, ",") + `]},{"field":"text","op":"contains","values":["plan"]}]}`
	}
	const every = `{"filter":[{"field":"text","op":"contains","values":["plan"]}]}`
	for _, c := range []struct{ who, body, want string }{
		{"member", every, "look open"}, // no archived ones, no private ones
		{"member", in("arch", "open"), "arch open"},
		{"member", in("priv", "attic", "dele", "theirs", "nothing"), ""},
		{"pcon", in("priv", "attic"), "attic priv"},
		{"owner", in("priv"), ""},
		{"guest", every, "look open priv"},
	} {
		got := titles(c.who, c.body)
		if got != c.want {
			t.Errorf("%s with %s: %q, want %q", c.who, c.body, got, c.want)
		}
	}
	member := as("member")
	for _, c := range []struct {
		body   string
		status int
		part   string
	}{
		{`{"filter":[{"field":"colour","op":"in","values":["red"]}]}`, 422, `"code":"filter_invalid","errors":[{"field":"filter[0].field","code":"unknown"`},
		{`{"sort":[{"field":"rank","direction":"asc"}]}`, 422, `"field":"sort[0].field","code":"needs_project"`},
		{`{"cursor":"x"}`, 422, `"field":"cursor"`},
		{`{"limit":201}`, 422, `"field":"limit"`},
		{`{"count":true}`, 200, `"count":4`},
		{`{}`, 200, `"next_cursor":null`},
	} {
		member.want("POST", inside+dbtest.One+"/tasks/query", c.body, c.status, c.part)
	}
	if last := listOf(t, member, fmt.Sprintf(`{"count":true,"limit":3,"cursor":%q}`, *listOf(t, member, `{"limit":3}`).Next)); *last.Count != 4 || len(last.Items) != 1 {
		t.Errorf("the last page has %d tasks and says %d, want 1 and 4", len(last.Items), *last.Count)
	}

	// The board: every status, also an empty one, the first 50 cards, and the way on through the list.
	if _, err := conn.Exec(t.Context(), `insert into tasks (workspace_id, project_id, number, type_id, status_id, title, rank, created_by, priority)
		select workspace_id, project_id, 1000 + n, type_id, status_id, 'T' || n, 'X' || lpad(n::text, 4, '0') || '1', created_by, n % 2 from tasks, generate_series(1, 1200) n where id = $1`, dbtest.ID("topen")); err != nil {
		t.Fatal(err)
	}
	var board struct {
		Columns []struct {
			Status string `json:"status_id"`
			Total  int
			listed
		}
	}
	for _, c := range []struct {
		filter       string
		total, cards int
	}{{`[]`, 1202, 50}, {`[{"field":"priority","op":"in","values":[1]}]`, 600, 50}, {`[{"field":"text","op":"contains","values":["T77"]}]`, 11, 11}, {`[{"field":"priority","op":"in","values":[4]}]`, 0, 0}} {
		answer := member.want("POST", inside+dbtest.One+"/tasks/board", fmt.Sprintf(`{"project_id":%q,"filter":%s}`, dbtest.ID("open"), c.filter), 200, "")
		if err := json.Unmarshal(answer.Body.Bytes(), &board); err != nil {
			t.Fatal(err)
		}
		first := board.Columns[0]
		if len(board.Columns) != 2 || first.Status != dbtest.ID("sopen") || first.Total != c.total || len(first.Items) != c.cards || (first.Next != nil) != (c.total > 50) || board.Columns[1].Total != 0 {
			t.Fatalf("%s: %d columns, the first with %d of %d", c.filter, len(board.Columns), len(first.Items), first.Total)
		}
		if first.Next == nil {
			continue
		}
		// The rest of the column with its cursor.
		seen, cursor := len(first.Items), first.Next
		last := first.Items[len(first.Items)-1].Rank
		conditions := strings.Replace(c.filter, "[", fmt.Sprintf(`[{"field":"project","op":"in","values":[%q]},{"field":"status","op":"in","values":[%q]},`, dbtest.ID("open"), dbtest.ID("sopen")), 1)
		conditions = strings.Replace(conditions, ",]", "]", 1)
		for cursor != nil {
			page := listOf(t, member, fmt.Sprintf(`{"filter":%s,"limit":200,"cursor":%q}`, conditions, *cursor))
			for _, s := range page.Items {
				if s.Rank <= last {
					t.Fatalf("%s after %s", s.Rank, last)
				}
				last = s.Rank
			}
			seen, cursor = seen+len(page.Items), page.Next
		}
		if seen != c.total {
			t.Errorf("%s: %d cards on all pages, want %d", c.filter, seen, c.total)
		}
	}
	if l := listOf(t, member, `{"count":true,"limit":1}`); *l.Count != 1001 || l.Next == nil {
		t.Errorf("counted %d, want 1001 for more than 1000", *l.Count)
	}
	for _, c := range []struct{ project, filter, part string }{
		{"open", `[{"field":"project","op":"in","values":[]}]`, `"field":"filter[0].field"`},
		{"open", `[{"field":"type","op":"like","values":["x"]}]`, `"field":"filter[0].op"`},
	} {
		member.want("POST", inside+dbtest.One+"/tasks/board", fmt.Sprintf(`{"project_id":%q,"filter":%s}`, dbtest.ID(c.project), c.filter), 422, c.part)
	}
}

// Somebody pages through 20,000 tasks while others add and delete. No task comes twice, and none is missing that was
// there all the time.
func TestPagingWhileOthersChange(t *testing.T) {
	as, conn := world(t, "http_paging")
	project := dbtest.ID("open")
	if _, err := conn.Exec(t.Context(), `insert into tasks (workspace_id, project_id, number, type_id, status_id, title, rank, created_by, due_date)
		select workspace_id, project_id, 1000 + n, type_id, status_id, case when n % 10 = 0 then 'goes' else 'stays' end, 'X' || lpad(((n * 7919) % 20011)::text, 6, '0') || '1', created_by, case when n % 3 > 0 then date '2027-01-01' + n % 50 end
		from tasks, generate_series(1, 20000) n where id = $1`, dbtest.ID("topen")); err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Exec(t.Context(), "analyze tasks"); err != nil {
		t.Fatal(err)
	}
	stop, stopped := make(chan struct{}), make(chan error, 1)
	other := dbtest.Connect(t, conn.Config().ConnString())
	go func() {
		for n := 0; ; n++ {
			select {
			case <-stop:
				stopped <- nil
				return
			default:
			}
			if _, err := other.Exec(t.Context(), `with gone as (update tasks set deleted_at = now() where id in (select id from tasks where title = 'goes' and deleted_at is null limit 20))
				insert into tasks (workspace_id, project_id, number, type_id, status_id, title, rank, created_by, due_date)
				select workspace_id, project_id, 100000 + $2 * 20 + n, type_id, status_id, 'new', 'X' || lpad((random() * 20000)::int::text, 6, '0') || 'V', created_by, date '2027-01-01' + n from tasks, generate_series(1, 20) n where id = $1`, dbtest.ID("topen"), n); err != nil {
				stopped <- err
				return
			}
		}
	}()
	for _, sort := range []string{`{"field":"rank","direction":"asc"}`, `{"field":"due_date","direction":"desc"}`} {
		seen, cursor, stay := map[string]bool{}, "", 0
		for {
			l := listOf(t, as("member"), fmt.Sprintf(`{"filter":[{"field":"project","op":"in","values":[%q]}],"sort":[%s],"limit":200,"cursor":%q}`, project, sort, cursor))
			for _, s := range l.Items {
				if seen[s.ID] {
					t.Fatalf("%s comes twice", s.Key)
				}
				seen[s.ID] = true
				if s.Title == "stays" {
					stay++
				}
			}
			if l.Next == nil {
				break
			}
			cursor = *l.Next
		}
		if stay != 18_000 {
			t.Errorf("sorted by %s: %d tasks, want all 18,000 that were there all the time", sort, stay)
		}
	}
	close(stop)
	if err := <-stopped; err != nil {
		t.Fatal(err)
	}
}

// Whoever has a list asks for the changes after its number. So a change that is not in the list must not be counted in it.
func TestListAndItsNumberAreOfOneMoment(t *testing.T) {
	as, conn := world(t, "http_one_moment")
	member, other := as("member"), dbtest.Connect(t, conn.Config().ConnString())
	for path, body := range map[string]string{"/tasks/query": `{}`, "/tasks/board": fmt.Sprintf(`{"project_id":%q}`, dbtest.ID("open"))} {
		seq := func(text []byte) (n int64) {
			var answer struct{ Seq int64 }
			if err := json.Unmarshal(text, &answer); err != nil {
				t.Fatal(err)
			}
			return answer.Seq
		}
		before := seq(member.want("POST", inside+dbtest.One+path, body, 200, "").Body.Bytes())
		tx, err := conn.Begin(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		if _, err := tx.Exec(t.Context(), "lock table workspace_counters in access exclusive mode; update workspace_counters set last_seq = last_seq + 1"); err != nil {
			t.Fatal(err)
		}
		answer := make(chan []byte, 1)
		go func() { answer <- member.want("POST", inside+dbtest.One+path, body, 200, "").Body.Bytes() }()
		for end := time.Now().Add(4 * time.Second); value[int](t, other, "select count(*) from pg_stat_activity where datname = current_database() and wait_event_type = 'Lock'") == 0; time.Sleep(5 * time.Millisecond) {
			if time.Now().After(end) {
				t.Fatal("the list does not wait for its number")
			}
		}
		if err := tx.Commit(t.Context()); err != nil {
			t.Fatal(err)
		}
		if after := seq(<-answer); after != before {
			t.Errorf("%s: the tasks were read at %d, and the number says %d", path, before, after)
		}
	}
}
