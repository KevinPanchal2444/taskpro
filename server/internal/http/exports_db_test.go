package http

import (
	"archive/zip"
	"bytes"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/KevinPanchal2444/taskpro/server/internal/db/dbtest"
	"github.com/KevinPanchal2444/taskpro/server/internal/exports"
	"github.com/KevinPanchal2444/taskpro/server/internal/files"
	"github.com/KevinPanchal2444/taskpro/server/internal/storage"
)

type exporting struct {
	t    *testing.T
	b    *browser
	conn *pgx.Conn
	take *exports.Service
}

func exportsOf(t *testing.T, b *browser, conn *pgx.Conn) *exporting {
	return &exporting{t, b, conn, &exports.Service{DB: b.s.DB, Files: b.s.Files, Log: slog.New(slog.DiscardHandler)}}
}

func (e *exporting) list() []ExportState {
	e.t.Helper()
	var seen struct{ Items []ExportState }
	if a := e.b.send("GET", inside+dbtest.One+"/exports", ""); a.Code != 200 || json.Unmarshal(a.Body.Bytes(), &seen) != nil {
		e.t.Fatalf("%d %s", a.Code, a.Body)
	}
	return seen.Items
}

// begin asks for an export and gives its id.
func (e *exporting) begin(body string) uuid.UUID {
	e.t.Helper()
	if a := e.b.send("POST", inside+dbtest.One+"/exports", body); a.Code != 204 {
		e.t.Fatalf("%d %s", a.Code, a.Body)
	}
	newest := e.list()[0]
	if queued := value[int](e.t, e.conn, "select count(*) from river.river_job where kind = 'run_export' and args->>'export' = $1", newest.ID.String()); newest.State != "waiting" || queued != 1 {
		e.t.Fatalf("%+v with %d jobs", newest, queued)
	}
	return newest.ID
}

func (e *exporting) content(id uuid.UUID) string {
	return inside + dbtest.One + "/exports/" + id.String() + "/content"
}

// open runs the export and unpacks it.
func (e *exporting) open(id uuid.UUID) map[string]string {
	e.t.Helper()
	if err := e.take.Work(e.t.Context(), id); err != nil {
		e.t.Fatal(err)
	}
	a := e.b.send("GET", e.content(id), "")
	seen := e.list()[0]
	if a.Code != 200 || seen.State != "finished" || seen.SizeBytes == nil || *seen.SizeBytes != int64(a.Body.Len()) {
		e.t.Fatalf("%d with %d bytes, %+v", a.Code, a.Body.Len(), seen)
	}
	z, err := zip.NewReader(bytes.NewReader(a.Body.Bytes()), int64(a.Body.Len()))
	if err != nil {
		e.t.Fatal(err)
	}
	parts := map[string]string{}
	for _, f := range z.File {
		in, err := f.Open()
		if err != nil {
			e.t.Fatal(err)
		}
		text, err := io.ReadAll(in)
		if err != nil {
			e.t.Fatal(err)
		}
		parts[f.Name] = string(text)
	}
	return parts
}

func linesOf[T any](t *testing.T, text string) (all []T) {
	t.Helper()
	for line := range strings.Lines(text) {
		var one T
		if err := json.Unmarshal([]byte(line), &one); err != nil {
			t.Fatalf("%v in %s", err, line)
		}
		all = append(all, one)
	}
	return all
}

func TestExport(t *testing.T) {
	as, conn := world(t, "http_export")
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := conn.Exec(t.Context(), sql, args...); err != nil {
			t.Fatalf("%v in %s", err, sql)
		}
	}
	// More tasks and comments than are read at once, and everything that a spreadsheet could take for a formula.
	exec(`update tasks set title = '=HYPERLINK("http://x")', description = E'Line\n<b> & "quoted"', custom = jsonb_build_object(t.id('field one'), '+1') where id = t.id('topen')`)
	exec(`insert into tasks (id, workspace_id, project_id, number, type_id, status_id, title, rank, created_by, external_author, parent_id)
		select t.id('many ' || n), t.id('one'), t.id('open'), 1000 + n, (select id from task_types where is_default and workspace_id = t.id('one')), t.id('sopen'), 'Many ' || n, 'X' || lpad(n::text, 4, '0') || '1', t.id('owner'), 'Zoë', t.id('topen')
		from generate_series(1, 450) n`)
	exec(`insert into comments (workspace_id, project_id, task_id, author_id, body) select t.id('one'), t.id('open'), t.id('many ' || (n % 3 + 1)), t.id('member'), 'Said ' || n from generate_series(1, 450) n`)
	exec(`insert into task_aliases (workspace_id, alias, project_id, task_id) values (t.id('one'), 'OLD-7', t.id('open'), t.id('topen'))`)
	exec(`insert into task_links (workspace_id, from_project_id, from_task_id, to_project_id, to_task_id, kind, created_by) values
		(t.id('one'), t.id('open'), t.id('many 1'), t.id('open'), t.id('many 2'), 'blocks', t.id('owner')), (t.id('one'), t.id('open'), t.id('many 1'), t.id('priv'), t.id('tpriv'), 'relates', t.id('owner'))`)
	exec(`update tasks set deleted_at = now(), deleted_by = t.id('owner') where id = t.id('many 9')`)
	exec(`delete from files; insert into files (id, workspace_id, project_id, task_id, uploaded_by, name, content_type, size_bytes, sha256, storage_key) values
		(t.id('there'), t.id('one'), t.id('open'), t.id('topen'), t.id('owner'), 'ä b.txt', 'text/plain', 5, sha256('hello'), 'there'),
		(t.id('lost'), t.id('one'), t.id('open'), t.id('topen'), t.id('owner'), 'lost.txt', 'text/plain', 5, sha256('hello'), 'lost-one'),
		(t.id('hidden'), t.id('one'), t.id('priv'), t.id('tpriv'), t.id('owner'), 'hidden.txt', 'text/plain', 5, sha256('hello'), 'hidden')`)
	owner := exportsOf(t, as("owner"), conn)
	for _, key := range []string{"there", "hidden"} {
		if err := files.Store(t.Context(), owner.b.s.Files, key, []byte("hello")); err != nil {
			t.Fatal(err)
		}
	}

	// A large file does not need its size in memory.
	large := strings.Repeat("0123456789abcdef", 4<<20)
	if err := files.Store(t.Context(), owner.b.s.Files, "large", []byte(large)); err != nil {
		t.Fatal(err)
	}
	exec("insert into files (id, workspace_id, project_id, task_id, uploaded_by, name, content_type, size_bytes, sha256, storage_key) values (t.id('large'), t.id('one'), t.id('open'), t.id('many 1'), t.id('owner'), 'large', 'text/plain', $1, sha256('x'), 'large')", len(large))
	big := owner.begin(`{"kind":"workspace"}`)
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	if err := owner.take.Work(t.Context(), big); err != nil {
		t.Fatal(err)
	}
	if runtime.ReadMemStats(&after); after.TotalAlloc-before.TotalAlloc > 30e6 {
		t.Errorf("%d bytes of memory for %d", after.TotalAlloc-before.TotalAlloc, len(large))
	}
	exec("delete from files where storage_key = 'large'; delete from exports")

	as("member").want("POST", inside+dbtest.One+"/exports", `{"kind":"workspace"}`, 403, `"forbidden"`)
	id := owner.begin(`{"kind":"workspace"}`)
	owner.b.want("POST", inside+dbtest.One+"/exports", `{"kind":"workspace"}`, 422, `"underway"`)
	owner.b.want("GET", owner.content(id), "", 404, `"not_found"`)
	parts := owner.open(id)
	var about exports.About
	if err := json.Unmarshal([]byte(parts[exports.AboutPart]), &about); err != nil {
		t.Fatal(err)
	}
	tasks, comments := linesOf[exports.Task](t, parts[exports.TasksPart]), linesOf[exports.Comment](t, parts[exports.CommentsPart])
	// The owner is no member of the private project, so it is as if it were not there.
	const visible = `(select count(*) from %s x join tasks t on t.id = x.%s join projects p on p.id = t.project_id where t.deleted_at is null and p.deleted_at is null and p.visibility = 'workspace' and p.workspace_id = t.id('one'))`
	if n := value[int](t, conn, "select "+fmt.Sprintf(visible, "tasks", "id")); n < 450 || len(tasks) != n || about.Tasks != n {
		t.Errorf("%d and %d tasks instead of %d", len(tasks), about.Tasks, n)
	}
	if n := value[int](t, conn, "select "+fmt.Sprintf(visible, "comments", "task_id")); n < 450 || len(comments) != n || about.Comments != n {
		t.Errorf("%d and %d comments instead of %d", len(comments), about.Comments, n)
	}
	for name, text := range parts {
		for _, hidden := range []string{dbtest.ID("tpriv"), dbtest.ID("priv"), "hidden.txt", "OLD-9"} {
			if strings.Contains(text, hidden) || strings.Contains(name, "hidden") {
				t.Errorf("%s names %s of a project that the person cannot see", name, hidden)
			}
		}
	}
	task := func(name string) exports.Task {
		at := slices.IndexFunc(tasks, func(t exports.Task) bool { return t.ID.String() == dbtest.ID(name) })
		if at < 0 {
			t.Fatalf("%s is missing", name)
		}
		return tasks[at]
	}
	if one := task("topen"); one.Title != `=HYPERLINK("http://x")` || one.Description != "Line\n<b> & \"quoted\"" || !slices.Contains(one.OldKeys, "OLD-7") || len(one.Files) != 2 || !strings.Contains(string(one.Custom), "+1") {
		t.Errorf("%+v", one)
	}
	if one := task("many 1"); one.ExternalAuthor != "Zoë" || one.Parent == nil || one.Parent.String() != dbtest.ID("topen") || len(one.Links) != 1 || one.Links[0].Kind != "blocks" || one.Links[0].To.String() != dbtest.ID("many 2") {
		t.Errorf("%+v", one)
	}
	if text := parts["files/"+dbtest.ID("there")+"/ä b.txt"]; text != "hello" || about.Files != 1 || len(about.MissingFiles) != 1 || about.MissingFiles[0].String() != dbtest.ID("lost") {
		t.Errorf("%q, %d files, missing %v, in %v", text, about.Files, about.MissingFiles, slices.Sorted(maps.Keys(parts)))
	}
	rows, err := csv.NewReader(strings.NewReader(strings.TrimPrefix(parts[exports.TablePart], "\uFEFF"))).ReadAll()
	if err != nil || len(rows) != len(tasks)+1 {
		t.Fatalf("%d rows, %v", len(rows), err)
	}
	at := slices.IndexFunc(rows, func(r []string) bool { return strings.HasPrefix(r[1], "'=HYPERLINK") })
	if at < 0 || !slices.Contains(rows[at], "'+1") {
		t.Errorf("no harmless cell for the formulas: %v", rows[:2])
	}

	// A newer one takes the place of the older, so that nobody fills the disk with them.
	was := value[string](t, conn, "select storage_key from exports")
	id = owner.begin(`{"kind":"workspace"}`)
	owner.open(id)
	if _, err := owner.b.s.Files.Head(t.Context(), was); !errors.Is(err, storage.ErrMissing) || len(owner.list()) != 1 {
		t.Errorf("%v, %d exports", err, len(owner.list()))
	}

	// It is only for the person, and only as long as they may make such a one.
	as("owner2").want("GET", owner.content(id), "", 404, `"not_found"`)
	if others := exportsOf(t, as("owner2"), conn).list(); len(others) != 0 {
		t.Errorf("%+v", others)
	}
	exec("update workspace_members set role = 'member' where user_id = t.id('owner')")
	owner.b.want("GET", owner.content(id), "", 404, `"not_found"`)
	exec("update workspace_members set role = 'owner' where user_id = t.id('owner')")
	owner.b.want("GET", owner.content(id), "", 200, "")
	exec("update exports set expires_at = now()")
	owner.b.want("GET", owner.content(id), "", 404, `"not_found"`)
	if left := owner.list(); len(left) != 0 {
		t.Errorf("%+v", left)
	}
}

func TestExportOfAProject(t *testing.T) {
	as, conn := world(t, "http_export_project")
	if _, err := conn.Exec(t.Context(), `insert into labels (id, workspace_id, name, color) values (t.id('l1'), t.id('one'), 'Of others', 'violet');
		insert into custom_fields (id, workspace_id, name, kind, options) values (t.id('f1'), t.id('one'), 'Of others', 'text', '[]'), (t.id('f2'), t.id('one'), 'Buyer', 'person', '[]');
		update tasks set custom = jsonb_build_object(t.id('f2'), t.id('member2')), description = 'Ask [@](user:' || t.id('admin') || ')' where id = t.id('tpriv')`); err != nil {
		t.Fatal(err)
	}
	manager := exportsOf(t, as("pman"), conn)
	parts := manager.open(manager.begin(`{"kind":"project","project_id":"` + dbtest.ID("priv") + `"}`))
	var about exports.About
	if err := json.Unmarshal([]byte(parts[exports.AboutPart]), &about); err != nil {
		t.Fatal(err)
	}
	if len(about.Projects) != 1 || about.Projects[0].Visibility != "private" || len(about.Projects[0].Statuses) == 0 || about.Tasks == 0 {
		t.Errorf("%+v", about)
	}
	for _, task := range linesOf[exports.Task](t, parts[exports.TasksPart]) {
		if task.Project != about.Projects[0].Key {
			t.Errorf("%+v", task)
		}
	}
	// Somebody may pass the file on, so it names nobody and nothing that the project does not name.
	said, named := parts[exports.TasksPart]+parts[exports.CommentsPart], map[string]bool{}
	for _, p := range about.People {
		named[p.ID.String()] = true
		if !strings.Contains(said, p.ID.String()) {
			t.Errorf("%s has nothing to do with the project", p.Name)
		}
	}
	for _, task := range linesOf[exports.Task](t, parts[exports.TasksPart]) {
		if !named[task.Author.String()] || task.Assignee != nil && !named[task.Assignee.String()] || !slices.ContainsFunc(about.Types, func(n exports.Named) bool { return n.ID == task.Type }) {
			t.Errorf("not known: %+v", task)
		}
	}
	if !named[dbtest.ID("member2")] || !named[dbtest.ID("admin")] || slices.ContainsFunc(about.Labels, func(n exports.Named) bool { return n.Name == "Of others" }) || !slices.ContainsFunc(about.Fields, func(f exports.Field) bool { return f.Name == "Buyer" }) || slices.ContainsFunc(about.Fields, func(f exports.Field) bool { return f.Name == "Of others" }) || strings.Contains(parts[exports.TablePart], "Of others") {
		t.Errorf("%+v", about)
	}
	for _, body := range []string{`{"kind":"project"}`, `{"kind":"workspace","project_id":"` + dbtest.ID("open") + `"}`, `{"kind":"personal"}`} {
		if a := as("owner").send("POST", inside+dbtest.One+"/exports", body); a.Code != 422 {
			t.Errorf("%s: %d %s", body, a.Code, a.Body)
		}
	}

	// The right is asked again while it is written.
	id := manager.begin(`{"kind":"project","project_id":"` + dbtest.ID("open") + `"}`)
	if _, err := conn.Exec(t.Context(), "update project_members set role = 'viewer' where user_id = t.id('pman')"); err != nil {
		t.Fatal(err)
	}
	if err := manager.take.Work(t.Context(), id); err != nil {
		t.Fatal(err)
	}
	if got := value[string](t, conn, "select concat_ws(' ', state, problem, storage_key) from exports where id = $1", id); got != "failed no_permission" {
		t.Error(got)
	}
	if err := manager.take.Work(t.Context(), id); !errors.Is(err, exports.ErrOver) {
		t.Errorf("a second job: %v", err)
	}
}

func TestExportOfTheAuditLog(t *testing.T) {
	as, conn := world(t, "http_export_audit")
	if _, err := conn.Exec(t.Context(), `insert into events (workspace_id, seq, kind, audience, is_audit, actor_id, via, person_id, data, ip)
		select t.id('one'), 100 + n, 'member.removed', 'admins', true, t.id('admin'), 'web', t.id('member'), '{"n":1}', '192.0.2.77' from generate_series(1, 450) n;
		insert into events (workspace_id, seq, kind, audience, is_audit, actor_id, via) values (t.id('one'), 900, 'workspace.updated', 'members', false, t.id('admin'), 'web');
		update workspace_counters set last_seq = 1000`); err != nil {
		t.Fatal(err)
	}
	admin := exportsOf(t, as("admin"), conn)
	parts := admin.open(admin.begin(`{"kind":"audit"}`))
	entries := linesOf[exports.Entry](t, parts["audit.jsonl"])
	if n := value[int](t, conn, "select count(*) from events where workspace_id = t.id('one') and is_audit"); n < 451 || len(entries) != n {
		t.Errorf("%d of %d entries", len(entries), n)
	}
	if e := entries[len(entries)-1]; e.Kind != "export.created" || e.Name != "admin" {
		t.Errorf("%+v", e)
	}
	if rows := strings.Count(parts["audit.csv"], "\n"); rows != len(entries)+1 {
		t.Errorf("%d rows", rows)
	}
	if strings.Contains(parts["audit.jsonl"]+parts["audit.csv"], "192.0.2.77") {
		t.Error("addresses of the internet are in it")
	}
}
