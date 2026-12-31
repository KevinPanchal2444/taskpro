package http

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/KevinPanchal2444/taskpro/server/internal/db/dbtest"
	"github.com/KevinPanchal2444/taskpro/server/internal/imports"
)

// importing is an import of somebody, whose job runs when the test says so.
type importing struct {
	t    *testing.T
	b    *browser
	conn *pgx.Conn
	id   string
}

type importSeen struct {
	State   string
	Problem *string
	Total   *int
	Done    int
	Result  imports.Result
	Options imports.Options
	Mapping imports.Mapping
	Found   imports.Found
}

func newImport(t *testing.T, b *browser, conn *pgx.Conn, source string) *importing {
	t.Helper()
	var made struct{ ID string }
	a := b.send("POST", inside+dbtest.One+"/imports", `{"source":"`+source+`"}`)
	if err := json.Unmarshal(a.Body.Bytes(), &made); a.Code != 200 || err != nil {
		t.Fatalf("%d %s", a.Code, a.Body)
	}
	return &importing{t, b, conn, made.ID}
}

func (i *importing) ask(method, path, body string, status int) string {
	i.t.Helper()
	a := i.b.send(method, inside+dbtest.One+"/imports/"+i.id+path, body)
	if a.Code != status {
		i.t.Fatalf("%s %s: %d %s", method, path, a.Code, a.Body)
	}
	return a.Body.String()
}

func (i *importing) see() (seen importSeen) {
	i.t.Helper()
	if err := json.Unmarshal([]byte(i.ask("GET", "", "", 200)), &seen); err != nil {
		i.t.Fatal(err)
	}
	return seen
}

func (i *importing) set(o imports.Options, m imports.Mapping) {
	i.t.Helper()
	body, err := json.Marshal(map[string]any{"options": o, "mapping": m})
	if err != nil {
		i.t.Fatal(err)
	}
	i.ask("PATCH", "", string(body), 200)
}

// job is the newest one in the queue.
func (i *importing) job() (job imports.Run) {
	i.t.Helper()
	if err := json.Unmarshal([]byte(value[string](i.t, i.conn, "select args::text from river.river_job where kind = 'run_import' and args->>'import' = $1 order by id desc limit 1", i.id)), &job); err != nil {
		i.t.Fatal(err)
	}
	return job
}

func (i *importing) work() {
	i.t.Helper()
	if err := i.b.s.Imports.Work(i.t.Context(), i.job()); err != nil {
		i.t.Fatal(err)
	}
}

func (i *importing) run(step string) importSeen {
	i.t.Helper()
	i.ask("POST", "/"+step, "", 204)
	i.work()
	return i.see()
}

func (i *importing) problems() string {
	i.t.Helper()
	var all []string
	for cursor := ""; ; {
		var some struct {
			Items      []imports.ImportProblem
			NextCursor *string `json:"next_cursor"`
		}
		if err := json.Unmarshal([]byte(i.ask("GET", "/problems?cursor="+strings.ReplaceAll(cursor, " ", "%20"), "", 200)), &some); err != nil {
			i.t.Fatal(err)
		}
		for _, p := range some.Items {
			out := ""
			if p.LeftOut {
				out = " left out"
			}
			all = append(all, fmt.Sprintf("%d %s %s %s%s", p.Line, p.Field, p.Code, p.Value, out))
		}
		if some.NextCursor == nil {
			return strings.Join(all, "\n")
		}
		cursor = *some.NextCursor
	}
}

// contents is everything of a project that an import writes, without what is different each time.
func contents(t *testing.T, conn *pgx.Conn, key string) string {
	t.Helper()
	return value[string](t, conn, `select coalesce(string_agg(concat_ws(' | ', t.number, y.name, s.name, s.category, above.number, t.title, t.description, t.priority, a.name, t.start_date, t.due_date,
			coalesce(t.external_author, c.name), t.completed_at is not null, t.version,
			(select string_agg(f.name || '=' || v.value, ',' order by f.name) from jsonb_each_text(t.custom) v join custom_fields f on f.id::text = v.key),
			(select string_agg(l.name, ',' order by l.name) from task_labels tl join labels l on l.id = tl.label_id where tl.task_id = t.id),
			(select string_agg(coalesce(m.external_author, w.name) || ': ' || m.body, ',' order by m.created_at, m.id) from comments m join auth.users w on w.id = m.author_id where m.task_id = t.id),
			(select string_agg(f.name || ' ' || f.size_bytes, ',' order by f.name) from files f where f.task_id = t.id),
			(select string_agg(k.kind || ' ' || o.number, ',' order by k.kind, o.number) from task_links k join tasks o on o.id = k.to_task_id where k.from_task_id = t.id)), E'\n' order by t.number), '')
		from tasks t join projects p on p.id = t.project_id join statuses s on s.id = t.status_id join task_types y on y.id = t.type_id left join tasks above on above.id = t.parent_id
		left join auth.users a on a.id = t.assignee_id join auth.users c on c.id = t.created_by where p.key = $1`, key)
}

const everythingThere = `select concat_ws(' ', (select count(*) from tasks), (select count(*) from projects), (select count(*) from labels), (select count(*) from statuses), (select count(*) from task_types),
	(select count(*) from custom_fields), (select count(*) from project_fields), (select count(*) from comments), (select count(*) from events), (select count(*) from task_watchers), (select sum(next_number) from projects))`

func TestImportOfATable(t *testing.T) {
	as, conn := world(t, "http_import")
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := conn.Exec(t.Context(), sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec("update auth.users set name = 'Ann Lee', email = 'ann@x.test' where id = t.id('member')")
	exec("update auth.users set name = 'Bob Ray', email = 'bob@x.test' where id = t.id('member2')")
	file, err := os.ReadFile("../imports/testdata/asana.csv")
	if err != nil {
		t.Fatal(err)
	}
	i := newImport(t, as("admin"), conn, "csv")
	i.ask("POST", "/start", "", 422)
	i.ask("PUT", "/content", string(file), 204)
	seen := i.see()
	if seen.State != "draft" || seen.Found.Tasks != 3 || len(seen.Found.Rows) != 3 || seen.Mapping.People[0].User == nil {
		t.Fatalf("%+v", seen)
	}
	// A new project, with a column that becomes a field.
	seen.Mapping.Projects = []imports.IntoProject{{Key: "ASA", Name: "From Asana", Made: true}}
	seen.Options.Columns[len(seen.Options.Columns)-1] = "new"
	i.set(seen.Options, seen.Mapping)
	before := value[string](t, conn, everythingThere)
	if seen = i.run("check"); seen.State != "ready" || seen.Result != (imports.Result{Created: 3}) || *seen.Total != 3 || seen.Done != 3 {
		t.Errorf("after the trial run: %+v", seen)
	}
	if after := value[string](t, conn, everythingThere); after != before {
		t.Errorf("the trial run has written something:\n%s\n%s", before, after)
	}
	if seen = i.run("start"); seen.State != "finished" || seen.Result != (imports.Result{Created: 3}) || i.problems() != "" {
		t.Errorf("%+v %s", seen, i.problems())
	}
	const want = `1 | Task | To do | todo | Prepare the launch | Ask the printer first | 0 | Ann Lee | 2027-01-10 | 2027-02-01 | admin | f | 1 | Effort=3 | launch,web
2 | Task | To do | todo | 1 | Write the text |  | 0 | Bob Ray | 2027-01-08 | admin | f | 1 | Effort=1.5
3 | Task | To do | todo | 2 | Choose pictures |  | 0 | admin | f | 1`
	if got := contents(t, conn, "ASA"); got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
	if got := value[string](t, conn, "select string_agg(kind || ' ' || via, ', ' order by seq) from events where kind like '%import%'"); got != "import.started web, tasks.imported import, import.finished import" {
		t.Error(got)
	}

	// A newer file: one task has changed there, one here, one is new, one was deleted here, and two lines cannot come over.
	exec("update tasks set title = 'Changed here' where title = 'Write the text'")
	exec("update tasks set deleted_at = now() where title = 'Choose pictures'")
	newer := strings.NewReplacer("Ask the printer first", "The printer said yes", "Write the text,To do", "Write all texts,To do", "Choose pictures", "Choose all pictures").Replace(string(file)) +
		"1205550000000004,2027-01-04,,,Send it,Later,,Nobody Known,2027-03-01,2027-02-01,,,,Something else,,,much\r\n1205550000000004,,,,Twice,,,,,,,,,,,,\r\n1205550000000005,,,,,To do,,,soon,,,,,,,,\r\n"
	i.ask("PUT", "/content", newer, 204)
	seen = i.see()
	if seen.Mapping.Projects[0].ID == nil || !seen.Mapping.Projects[0].Made || len(seen.Mapping.Statuses) != 2 {
		t.Errorf("a newer file loses what was chosen: %+v", seen.Mapping)
	}
	want2 := imports.Result{Created: 1, Changed: 1, Unchanged: 1, LeftOut: 3}
	if seen = i.run("check"); seen.Result != want2 {
		t.Errorf("%+v\n%s", seen.Result, i.problems())
	}
	trial := i.problems()
	if seen = i.run("start"); seen.Result != want2 || seen.State != "finished" {
		t.Errorf("%+v\n%s", seen, i.problems())
	}
	if got := i.problems(); got != trial {
		t.Errorf("trial:\n%s\nrun:\n%s", trial, got)
	}
	for _, part := range []string{"changed_here", "deleted_here  left out", "assignee no_account Nobody Known", "start after_due 2027-03-01", "parent no_parent Something else", "Effort wrong_value much", "twice  left out", "title no_title  left out", "start no_date soon"} {
		if !strings.Contains(trial, part) {
			t.Errorf("no word of %q in\n%s", part, trial)
		}
	}
	if got := value[string](t, conn, "select string_agg(title || ' ' || version, ', ' order by number) from tasks t join projects p on p.id = t.project_id where p.key = 'ASA' and t.deleted_at is null"); got != "Prepare the launch 2, Changed here 2, Send it 1" {
		t.Error(got)
	}
	// Once more: nothing happens.
	if seen = i.run("start"); seen.Result.Created+seen.Result.Changed != 0 {
		t.Errorf("a third time: %+v", seen.Result)
	}

	// Who runs it may have lost the right meanwhile, and the key may be taken.
	i.ask("POST", "/start", "", 204)
	exec("update workspace_members set role = 'member' where user_id = t.id('admin')")
	i.work()
	if got := value[string](t, conn, "select state || ' ' || problem from imports where id = $1", i.id); got != "failed no_permission" {
		t.Error(got)
	}
	other := newImport(t, as("owner"), conn, "csv")
	other.ask("PUT", "/content", "Title\nx\n", 204)
	other.set(imports.Options{}, imports.Mapping{Projects: []imports.IntoProject{{Key: "ASA", Name: "Again"}}})
	if seen = other.run("check"); seen.State != "draft" || seen.Problem == nil || *seen.Problem != "key_taken" {
		t.Errorf("%+v", seen)
	}
	// Nobody may say that a project was made by an import. The numbers in it could be chosen then.
	open := uuid.MustParse(dbtest.ID("open"))
	other.set(imports.Options{}, imports.Mapping{Projects: []imports.IntoProject{{ID: &open, Made: true}}})
	if other.see().Mapping.Projects[0].Made {
		t.Error("made is believed")
	}
	other.ask("PATCH", "", `{"options":{},"mapping":{"projects":[{"from":"","id":"`+dbtest.ID("theirs")+`"}]}}`, 422)
}

// However often a run is stopped, the project is the same as after one that was not.
func TestImportThatIsStopped(t *testing.T) {
	as, conn := world(t, "http_import_stopped")
	var file strings.Builder
	file.WriteString("Id,Title,Status,Labels,Parent,Priority\n")
	for n := range 1200 {
		fmt.Fprintf(&file, "k%d,Task %d,%s,\"l%d,l%d\",k%d,%s\n", n, n, []string{"Open", "Doing", "Done"}[n%3], n%40, n%7, n*7+1, []string{"high", "low"}[n%2])
	}
	s := as("owner").s
	start := func(key string) *importing {
		i := newImport(t, as("owner"), conn, "csv")
		i.ask("PUT", "/content", file.String(), 204)
		i.set(imports.Options{}, imports.Mapping{Projects: []imports.IntoProject{{Key: key, Name: key}}})
		i.run("check")
		i.ask("POST", "/start", "", 204)
		return i
	}
	whole := start("WHOLE")
	begin := time.Now()
	whole.work()
	took := time.Since(begin)
	want := contents(t, conn, "WHOLE")
	if strings.Count(want, "\n") != 1199 {
		t.Fatalf("%.500s", want)
	}
	for round := range 2 {
		stopped := start(fmt.Sprint("STOP", round))
		job := stopped.job()
		stops := 0
		for {
			ctx, cancel := context.WithTimeout(t.Context(), time.Duration(rand.Int64N(int64(took/2)))+20*time.Millisecond) // #nosec G404 -- no secret
			// Two at once, as when a server is thought dead and is not.
			second := make(chan error, 1)
			go func() { second <- s.Imports.Work(ctx, job) }()
			err := errors.Join(s.Imports.Work(ctx, job), <-second)
			cancel()
			state := value[string](t, conn, "select state from imports where id = $1", stopped.id)
			if state != "running" {
				t.Logf("stopped %d times, then %s: %v", stops, state, err)
				break
			}
			if stops++; stops > 200 {
				t.Fatalf("it never ends: %v", err)
			}
		}
		if got := contents(t, conn, fmt.Sprint("STOP", round)); got != want {
			t.Errorf("not the same after %d stops", stops)
		}
		if seen := stopped.see(); seen.State != "finished" || seen.Done != 1200 {
			t.Errorf("%+v", seen)
		}
	}
	cancelled := start("HALF")
	done, half := make(chan error, 1), cancelled.job()
	go func() { done <- s.Imports.Work(t.Context(), half) }()
	time.Sleep(took / 4)
	cancelled.ask("POST", "/cancel", "", 204)
	if err := <-done; !errors.Is(err, imports.ErrOver) {
		t.Error(err)
	}
	if seen := cancelled.see(); seen.State != "cancelled" {
		t.Errorf("%+v", seen)
	}
	if seen := cancelled.run("start"); seen.State != "finished" || strings.Count(contents(t, conn, "HALF"), "\n") != 1199 {
		t.Errorf("after going on: %+v", seen)
	}
}
