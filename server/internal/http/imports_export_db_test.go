package http

import (
	"archive/zip"
	"bytes"
	"cmp"
	"compress/flate"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/KevinPanchal2444/taskpro/server/internal/db/dbtest"
	"github.com/KevinPanchal2444/taskpro/server/internal/exports"
	"github.com/KevinPanchal2444/taskpro/server/internal/files"
	"github.com/KevinPanchal2444/taskpro/server/internal/imports"
	"github.com/KevinPanchal2444/taskpro/server/internal/workspaces"
)

// rich fills a workspace with everything that an export holds.
func rich(t *testing.T, conn *pgx.Conn, b *browser) {
	t.Helper()
	for _, sql := range []string{
		`insert into project_members (workspace_id, project_id, user_id, role) values (t.id('one'), t.id('priv'), t.id('owner'), 'manager')`,
		`update projects set description = 'What we do' where id = t.id('priv')`,
		`insert into labels (id, workspace_id, name, color) values (t.id('l1'), t.id('one'), 'Größe', 'violet'), (t.id('l2'), t.id('one'), 'a, b', 'amber')`,
		`insert into task_types (id, workspace_id, name, icon, color, position) values (t.id('y1'), t.id('one'), 'Seal', 'bug', 'pink', 50)`,
		`insert into statuses (id, workspace_id, project_id, name, category, color, position) values (t.id('s1'), t.id('one'), t.id('open'), 'Checked by two', 'done', 'violet', 0)`,
		`insert into custom_fields (id, workspace_id, name, kind, options) values (t.id('f1'), t.id('one'), 'Count', 'number', '[]'), (t.id('f2'), t.id('one'), 'Agreed', 'checkbox', '[]'), (t.id('f3'), t.id('one'), 'Day', 'date', '[]'),
			(t.id('f4'), t.id('one'), 'Buyer', 'person', '[]'), (t.id('f5'), t.id('one'), 'Phase', 'select', '[{"id":"a","name":"One","color":"red"},{"id":"b","name":"Two, late","color":"cyan"}]'),
			(t.id('f6'), t.id('one'), 'Places', 'multi_select', '[{"id":"a","name":"Rome","color":"green"},{"id":"b","name":"Bonn","color":"pink"}]'), (t.id('f7'), t.id('one'), 'Site', 'url', '[]')`,
		`insert into project_fields (workspace_id, project_id, field_id, position) select t.id('one'), t.id('open'), t.id('f' || n), 10 + n from generate_series(1, 7) n`,
		`insert into tasks (id, workspace_id, project_id, number, type_id, status_id, title, description, priority, rank, created_by, external_author, assignee_id, parent_id, start_date, due_date, custom, created_at, updated_at, completed_at)
			select t.id('many ' || n), t.id('one'), t.id('open'), 1000 + n, t.id('y1'), case when n % 3 = 0 then t.id('s1') else t.id('sopen') end, 'Many ' || n, case when n % 2 = 0 then 'Text ' || n else '' end, n % 5, 'X' || lpad((n * 7 % 451)::text, 4, '0') || '1',
				t.id('member'), case when n % 4 = 0 then 'Zoë' end, case when n % 6 = 0 then t.id('member2') end, case when n > 400 then t.id('many ' || (n - 400)) end, '2026-01-01'::date + n, '2026-02-01'::date + n, '{}',
				'2025-01-01'::timestamptz + n * interval '1 hour', '2025-06-01'::timestamptz + n * interval '1 hour', case when n % 3 = 0 then '2025-05-01'::timestamptz end from generate_series(1, 450) n`,
		`update tasks set custom = jsonb_build_object(t.id('f1'), 1234.5, t.id('f2'), true, t.id('f3'), '2026-03-04', t.id('f4'), t.id('member'), t.id('f5'), 'b', t.id('f6'), '["a","b"]'::jsonb, t.id('f7'), 'https://a.test/x?y=1&z=2'),
			description = 'Ask [@](user:' || t.id('member') || ') or [@](user:' || t.id('admin2') || E').\n\n![a *b*](file:' || t.id('p1') || ') and [x](file:' || t.id('p2') || ')' where id = t.id('many 1')`,
		`insert into task_labels (workspace_id, project_id, task_id, label_id) select t.id('one'), t.id('open'), t.id('many ' || n), t.id('l' || (n % 2 + 1)) from generate_series(1, 50) n`,
		`insert into comments (id, workspace_id, project_id, task_id, author_id, external_author, body, created_at, edited_at) select t.id('said ' || n), t.id('one'), t.id('open'), t.id('many ' || (n % 3 + 1)), t.id('member'), case when n % 5 = 0 then 'Zoë' end,
			'Said ' || n || ' to [@](user:' || t.id('member') || ')', '2025-01-01'::timestamptz + n * interval '1 minute', case when n % 7 = 0 then '2025-08-01'::timestamptz end from generate_series(1, 450) n`,
		`insert into task_links (workspace_id, from_project_id, from_task_id, to_project_id, to_task_id, kind, created_by) values
			(t.id('one'), t.id('open'), t.id('many 1'), t.id('open'), t.id('many 449'), 'blocks', t.id('owner')), (t.id('one'), t.id('open'), t.id('many 1'), t.id('priv'), t.id('tpriv'), 'relates', t.id('owner'))`,
		`delete from files`,
		`insert into files (id, workspace_id, project_id, task_id, comment_id, uploaded_by, name, content_type, size_bytes, sha256, storage_key, created_at) values
			(t.id('p1'), t.id('one'), t.id('open'), t.id('many 1'), null, t.id('member'), 'ä b.txt', 'text/plain', 5, sha256('hello'), 'first', '2025-01-02'),
			(t.id('p2'), t.id('one'), t.id('open'), t.id('many 1'), t.id('said 3'), t.id('member'), 'x.txt', 'text/plain', 6, sha256('second'), 'second', '2025-01-03')`,
	} {
		if _, err := conn.Exec(t.Context(), sql); err != nil {
			t.Fatalf("%v in %s", err, sql)
		}
	}
	for key, text := range map[string]string{"first": "hello", "second": "second"} {
		if err := files.Store(t.Context(), b.s.Files, key, []byte(text)); err != nil {
			t.Fatal(err)
		}
	}
}

// empty leaves the people and the usual type of a workspace.
func empty(t *testing.T, conn *pgx.Conn) {
	t.Helper()
	if _, err := conn.Exec(t.Context(), "truncate projects, labels, custom_fields, imports cascade; delete from task_types where not is_default"); err != nil {
		t.Fatal(err)
	}
}

// told is an export without what is different in another installation: names instead of ids.
func told(t *testing.T, parts map[string]string) string {
	t.Helper()
	var about exports.About
	if err := json.Unmarshal([]byte(parts[exports.AboutPart]), &about); err != nil {
		t.Fatal(err)
	}
	tasks, comments := linesOf[exports.Task](t, parts[exports.TasksPart]), linesOf[exports.Comment](t, parts[exports.CommentsPart])
	names := map[string]string{}
	for _, p := range about.People {
		names[p.ID.String()] = p.Name
	}
	for _, n := range slices.Concat(about.Types, about.Labels) {
		names[n.ID.String()] = fmt.Sprint(n.Name, " ", n.Color, " ", n.Icon)
	}
	fields := map[string]string{}
	for _, f := range about.Fields {
		fields[f.ID.String()] = f.Name + " " + f.Kind
		var options []workspaces.Option
		_ = json.Unmarshal(f.Options, &options)
		for _, o := range options {
			names[f.ID.String()+o.ID] = o.Name + " " + o.Color
		}
	}
	var out []string
	say := func(all ...any) { out = append(out, fmt.Sprintf("%v", all)) }
	for _, p := range about.Projects {
		var statuses, used []string
		for _, s := range p.Statuses {
			names[s.ID.String()] = s.Name
			statuses = append(statuses, s.Name+" "+s.Category+" "+s.Color)
		}
		for _, f := range p.Fields {
			used = append(used, fields[f.String()])
		}
		slices.Sort(used)
		say("project", p.Key, p.Name, p.Description, p.Visibility, p.DefaultRole, statuses, used, p.Tasks)
	}
	keys := map[string]string{}
	for _, task := range tasks {
		keys[task.ID.String()] = fmt.Sprint(task.Project, "-", task.Number)
		for _, f := range task.Files {
			names[f.ID.String()] = f.Name
		}
	}
	name := func(id *uuid.UUID) string {
		if id == nil {
			return ""
		}
		return cmp.Or(names[id.String()], keys[id.String()])
	}
	text := func(text string) string {
		for id, name := range names {
			if len(id) == 36 {
				text = strings.ReplaceAll(text, id, name)
			}
		}
		return text
	}
	slices.SortFunc(tasks, func(a, b exports.Task) int {
		return cmp.Or(cmp.Compare(a.Project, b.Project), cmp.Compare(a.Rank, b.Rank), cmp.Compare(a.Number, b.Number))
	})
	said := map[uuid.UUID]string{}
	for _, c := range comments {
		said[c.ID] = c.Body
	}
	for _, task := range tasks {
		custom := map[string]any{}
		_ = json.Unmarshal(task.Custom, &custom)
		var values, labels []string
		for id, v := range custom {
			is := fmt.Sprint(v)
			if all, ok := v.([]any); ok {
				is = ""
				for _, one := range all {
					is += names[id+one.(string)] + ";"
				}
			} else if known := cmp.Or(names[id+is], names[is]); known != "" {
				is = known
			}
			values = append(values, fields[id]+"="+is)
		}
		slices.Sort(values)
		for _, l := range task.Labels {
			labels = append(labels, name(&l))
		}
		slices.Sort(labels)
		say(keys[task.ID.String()], task.OldKeys, task.Title, text(task.Description), name(&task.Type), name(&task.Status), task.Priority, name(task.Parent), name(task.Assignee), cmp.Or(task.ExternalAuthor, name(&task.Author)),
			task.Start, task.Due, task.Created, task.Updated, task.Completed, labels, values)
		var links []string
		for _, l := range task.Links {
			links = append(links, l.Kind+" "+l.Key)
		}
		slices.Sort(links)
		say(links)
		for _, f := range task.Files {
			in := ""
			if f.Comment != nil {
				in = said[*f.Comment][:7]
			}
			say(f.Name, f.Type, f.Bytes, f.SHA256, name(&f.Author), f.Created, in, parts["files/"+f.ID.String()+"/"+f.Name])
		}
		for _, c := range comments {
			if c.Task == task.ID {
				say(cmp.Or(c.ExternalAuthor, name(&c.Author)), text(c.Body), c.Created, c.Edited)
			}
		}
	}
	return strings.Join(out, "\n")
}

func compare(t *testing.T, got, want string) {
	t.Helper()
	if got == want {
		return
	}
	is, should := strings.Split(got, "\n"), strings.Split(want, "\n")
	shown := 0
	for n := range max(len(is), len(should)) {
		a, b := "", ""
		if n < len(is) {
			a = is[n]
		}
		if n < len(should) {
			b = should[n]
		}
		if a != b && shown < 6 {
			shown++
			t.Errorf("line %d\n is     %.700s\n should %.700s", n, a, b)
		}
	}
}

// An export goes into an empty installation, and gives the same there.
func TestImportOfAnExport(t *testing.T) {
	fromAs, fromConn := world(t, "http_export_from")
	rich(t, fromConn, fromAs("owner"))
	from := exportsOf(t, fromAs("owner"), fromConn)
	id := from.begin(`{"kind":"workspace"}`)
	want := told(t, from.open(id))
	archive := from.b.send("GET", from.content(id), "").Body.String()

	as, conn := world(t, "http_export_into")
	empty(t, conn)
	b := as("owner")
	b.s.Imports.MaxFile = 1000
	start := func() *importing {
		t.Helper()
		i := newImport(t, b, conn, "taskpro")
		i.ask("PUT", "/content", archive, 204)
		if seen := i.run("check"); seen.State != "ready" || seen.Result.Created != *seen.Total || seen.Result.LeftOut != 0 {
			t.Fatalf("%+v %v\n%s", seen.Result, *seen.Problem, i.problems())
		}
		if n := value[int](t, conn, "select count(*) from projects"); n != 0 {
			t.Fatalf("a check makes %d projects", n)
		}
		i.ask("POST", "/start", "", 204)
		return i
	}
	again := func() string {
		t.Helper()
		into := exportsOf(t, b, conn)
		return told(t, into.open(into.begin(`{"kind":"workspace"}`)))
	}
	i := start()
	begin := time.Now()
	i.work()
	took := time.Since(begin)
	if seen := i.see(); seen.State != "finished" {
		t.Fatalf("%v\n%s", *seen.Problem, i.problems())
	}
	t.Log(i.problems())
	compare(t, again(), want)

	// The same once more changes nothing.
	i.run("check")
	if seen := i.run("start"); seen.Result.Created+seen.Result.Changed+seen.Result.Comments+seen.Result.Files+seen.Result.LeftOut != 0 || seen.Result.Unchanged != *seen.Total {
		t.Errorf("%+v", seen.Result)
	}
	// A newer export brings what is new since.
	if _, err := fromConn.Exec(t.Context(), `update tasks set title = 'Newer' where id = t.id('many 7'); insert into comments (workspace_id, project_id, task_id, author_id, body) values (t.id('one'), t.id('open'), t.id('many 8'), t.id('member'), 'Newer')`); err != nil {
		t.Fatal(err)
	}
	id = from.begin(`{"kind":"workspace"}`)
	from.open(id)
	i.ask("PUT", "/content", from.b.send("GET", from.content(id), "").Body.String(), 204)
	i.run("check")
	if seen := i.run("start"); seen.Result.Created != 0 || seen.Result.Changed != 1 || seen.Result.Comments != 1 {
		t.Errorf("%+v", seen.Result)
	}

	// Stopped at random moments, with two at work at once, it becomes the same. A little later each time: a machine that has
	// become slower meanwhile would otherwise never come to an end.
	empty(t, conn)
	stopped := start()
	stops := 0
	for job := stopped.job(); ; stops++ {
		ctx, cancel := context.WithTimeout(t.Context(), time.Duration(float64(took)*(0.05+rand.Float64()/2)*math.Pow(1.05, float64(stops)))) // #nosec G404 -- no secret
		second := make(chan error, 1)
		go func() { second <- b.s.Imports.Work(ctx, job) }()
		err := errors.Join(b.s.Imports.Work(ctx, job), <-second)
		cancel()
		if stopped.see().State != "running" {
			break
		}
		if stops > 100 {
			t.Fatal("it never ends:", err)
		}
	}
	t.Logf("whole in %v, then stopped %d times", took, stops)
	compare(t, again(), want)
	if left := value[int](t, conn, "select count(*) from import_items where problem like '%left_out%'"); left != 0 {
		t.Error(stopped.problems())
	}
}

// Whoever has no account, and whoever cannot see a private project, is told and not invented.
func TestExportIntoAProjectThatIsThere(t *testing.T) {
	as, conn := world(t, "http_export_there")
	b := as("owner")
	rich(t, conn, b)
	if _, err := conn.Exec(t.Context(), `insert into custom_fields (id, workspace_id, name, kind, options, archived_at) values (t.id('f8'), t.id('one'), 'Old one', 'text', '[]', now()),
			(t.id('f9'), t.id('one'), 'Many', 'select', (select jsonb_agg(jsonb_build_object('id', 'o' || n, 'name', 'N' || n, 'color', 'red', 'archived', n <= 60)) from generate_series(1, 120) n), null);
		insert into project_fields (workspace_id, project_id, field_id, position) values (t.id('one'), t.id('priv'), t.id('f4'), 1), (t.id('one'), t.id('priv'), t.id('f9'), 2);
		update tasks set assignee_id = t.id('pman'), custom = jsonb_build_object(t.id('f4'), t.id('pman'), t.id('f8'), 'kept', t.id('f9'), 'o120') where id = t.id('tpriv')`); err != nil {
		t.Fatal(err)
	}
	b.s.Exports = &exports.Service{DB: b.s.DB, Files: b.s.Files, Log: slog.New(slog.DiscardHandler)}
	from := exportsOf(t, b, conn)
	id := from.begin(`{"kind":"workspace"}`)
	from.open(id)
	i := newImport(t, b, conn, "taskpro")
	i.ask("PUT", "/content", from.b.send("GET", from.content(id), "").Body.String(), 204)
	// The fields are made anew here, as in another workspace.
	if _, err := conn.Exec(t.Context(), "update custom_fields set name = 'Once ' || name"); err != nil {
		t.Fatal(err)
	}
	seen := i.see()
	keys := map[string]bool{}
	for _, p := range seen.Mapping.Projects {
		if p.ID != nil || p.Key == "" || p.Key == p.From || keys[p.Key] {
			t.Errorf("%+v", p)
		}
		keys[p.Key] = true
	}
	// Only the private one, and one person without an account.
	at := slices.IndexFunc(seen.Mapping.Projects, func(p imports.IntoProject) bool { return p.From == "PRF" })
	if at < 0 {
		t.Fatalf("%+v", seen.Mapping.Projects)
	}
	seen.Options.Chosen = []string{"PRF"}
	i.set(seen.Options, seen.Mapping)
	if seen = i.run("check"); seen.State != "ready" {
		t.Fatalf("%+v", seen)
	}
	if seen = i.run("start"); seen.State != "finished" || !strings.Contains(i.problems(), "assignee no_access pman") || !strings.Contains(i.problems(), "Buyer no_access pman") || !strings.Contains(i.problems(), "Old one no_field kept") {
		t.Errorf("%+v\n%s", seen, i.problems())
	}
	made := seen.Mapping.Projects[0].ID
	// Later somebody lets them in, and the next import assigns the task.
	if _, err := conn.Exec(t.Context(), "insert into project_members (workspace_id, project_id, user_id, role) values (t.id('one'), $1, t.id('pman'), 'manager')", seen.Mapping.Projects[0].ID); err != nil {
		t.Fatal(err)
	}
	i.run("check")
	if seen = i.run("start"); seen.Result.Changed != 1 || strings.Contains(i.problems(), "no_access") {
		t.Errorf("%+v\n%s", seen.Result, i.problems())
	}
	if got := value[string](t, conn, `select concat_ws(' ', t.assignee_id = t.id('pman'), (select f.name from custom_fields f where t.custom->>f.id::text = t.id('pman')::text),
		(select count(*) from custom_fields f, jsonb_array_elements(f.options) o where f.name = 'Many' and o->>'name' = 'N120' and t.custom->>f.id::text = o->>'id')) from tasks t where project_id = $1 and number = 1`, made); got != "t Buyer 1" {
		t.Error(got)
	}
	// PRF-1 is the key of a task that is here, and stays its own.
	if n := value[int](t, conn, "select count(*) from task_aliases where alias like 'PRF-%'"); n != 0 {
		t.Errorf("%d keys of another project", n)
	}
	if _, err := conn.Exec(t.Context(), "delete from project_members where project_id = $1 and user_id = t.id('pman')", seen.Mapping.Projects[0].ID); err != nil {
		t.Fatal(err)
	}
	if got := value[string](t, conn, "select concat_ws(' ', p.visibility, (select count(*) from project_members m where m.project_id = p.id)) from projects p where id = $1", made); got != "private 1" {
		t.Error("the project is", got)
	}
}

func TestPreparedArchives(t *testing.T) {
	as, conn := world(t, "http_export_prepared")
	b := as("owner")
	i := newImport(t, b, conn, "taskpro")
	type entry struct {
		name, text string
		claims     uint64 // unpacked size, if it lies
	}
	about := entry{name: exports.AboutPart, text: `{"format":"taskpro-export","version":1,"projects":[{"key":"NEW","name":"New","visibility":"workspace","default_role":"contributor","tasks":1}]}`}
	tasks, comments := entry{name: exports.TasksPart, text: `{"id":"` + dbtest.ID("a") + `","project":"NEW","number":1,"title":"A"}` + "\n"}, entry{name: exports.CommentsPart}
	pack := func(entries ...entry) string {
		var out bytes.Buffer
		z := zip.NewWriter(&out)
		for _, e := range entries {
			if e.claims == 0 {
				w, err := z.Create(e.name)
				if err == nil {
					_, err = io.WriteString(w, e.text)
				}
				if err != nil {
					t.Fatal(err)
				}
				continue
			}
			var packed bytes.Buffer
			f, _ := flate.NewWriter(&packed, flate.BestCompression)
			_, _ = io.WriteString(f, e.text)
			_ = f.Close()
			w, err := z.CreateRaw(&zip.FileHeader{Name: e.name, Method: zip.Deflate, CompressedSize64: uint64(packed.Len()), UncompressedSize64: e.claims})
			if err == nil {
				_, err = w.Write(packed.Bytes())
			}
			if err != nil {
				t.Fatal(err)
			}
		}
		if err := z.Close(); err != nil {
			t.Fatal(err)
		}
		return out.String()
	}
	good := pack(tasks, comments, about)
	many := make([]entry, 100_001)
	for n := range many {
		many[n].name = fmt.Sprintf("files/%s/x", uuid.New())
	}
	var long bytes.Buffer
	z := zip.NewWriter(&long)
	for n := range 400 {
		if _, err := z.CreateHeader(&zip.FileHeader{Name: fmt.Sprint(n), Comment: strings.Repeat("x", 60_000)}); err != nil {
			t.Fatal(err)
		}
	}
	_ = z.Close()
	for name, c := range map[string]struct{ content, code string }{
		"no archive":             {"Title\nA", "no_export"},
		"half of one":            {good[:len(good)/2], "no_export"},
		"another archive":        {pack(entry{name: "a.txt", text: "x"}), "no_export"},
		"the audit log":          {pack(entry{name: "audit.jsonl"}, entry{name: "audit.csv"}), "no_export"},
		"a name that climbs":     {pack(tasks, comments, about, entry{name: "../../etc/passwd", text: "x"}), "no_export"},
		"a file that climbs":     {pack(tasks, comments, about, entry{name: "files/" + dbtest.ID("a") + "/../../../x", text: "x"}), "no_export"},
		"a backslash":            {pack(tasks, comments, about, entry{name: "files/" + dbtest.ID("a") + `/..\x`, text: "x"}), "no_export"},
		"the same twice":         {pack(tasks, tasks, comments, about), "no_export"},
		"no tasks":               {pack(comments, about), "no_export"},
		"a newer version":        {pack(tasks, comments, entry{name: exports.AboutPart, text: `{"format":"taskpro-export","version":2}`}), "export_newer"},
		"unpacks to 1 TB":        {pack(tasks, comments, about, entry{"files/" + dbtest.ID("a") + "/x", "x", 1 << 40}), "export_too_large"},
		"a number that turns":    {pack(tasks, comments, about, entry{"files/" + dbtest.ID("a") + "/x", "x", 1<<64 - 10}), "export_too_large"},
		"200 times its size":     {pack(tasks, comments, about, entry{name: "files/" + dbtest.ID("a") + "/x", text: strings.Repeat("0", 150e6)}), "export_too_large"},
		"millions of projects":   {pack(tasks, comments, entry{name: exports.AboutPart, text: `{"format":"taskpro-export","version":1,"projects":[` + strings.Repeat("{},", 5e6) + "{}]}"}), "export_too_large"},
		"3,000 fields":           {pack(tasks, comments, entry{name: exports.AboutPart, text: `{"format":"taskpro-export","version":1,"fields":[` + strings.Join(numbered(3000, `{"kind":"url","name":"%d"}`), ",") + "]}"}), "export_too_large"},
		"6,000 projects":         {pack(tasks, comments, entry{name: exports.AboutPart, text: `{"format":"taskpro-export","version":1,"projects":[` + strings.Join(numbered(6000, `{"key":"K%d"}`), ",") + "]}"}), "export_too_large"},
		"too many entries":       {pack(append(many, tasks, comments, about)...), "export_too_large"},
		"a long list of entries": {long.String(), "export_too_large"},
	} {
		if answer := i.ask("PUT", "/content", c.content, 422); !strings.Contains(answer, `"`+c.code+`"`) {
			t.Errorf("%s: %s, want %s", name, answer, c.code)
		}
	}

	// What only shows while it is read ends the run, and nothing comes over.
	line := func(id, more string) string {
		return `{"id":"` + dbtest.ID(id) + `","project":"NEW","number":1` + more + "}\n"
	}
	for name, archive := range map[string]string{
		"more than it says":       pack(entry{exports.TasksPart, strings.Repeat(line("a", `,"title":"A"`), 3), 100}, comments, about),
		"less than it says":       pack(entry{exports.TasksPart, line("a", `,"title":"A"`), 5000}, comments, about),
		"no lines":                pack(entry{name: exports.TasksPart, text: "x"}, comments, about),
		"an endless line":         pack(entry{name: exports.TasksPart, text: strings.Repeat("x", 9<<20)}, comments, about),
		"a task twice":            pack(entry{name: exports.TasksPart, text: line("a", "") + line("a", "")}, comments, about),
		"comments here and there": pack(tasks, entry{name: exports.CommentsPart, text: `{"task":"` + dbtest.ID("a") + "\"}\n{\"task\":\"" + dbtest.ID("b") + "\"}\n{\"task\":\"" + dbtest.ID("a") + "\"}\n"}, about),
		"too large: links":        pack(entry{name: exports.TasksPart, text: line("a", `,"links":[`+strings.Repeat("{},", 1e6)+"{}]")}, comments, about),
		"too large: files":        pack(entry{name: exports.TasksPart, text: line("a", `,"files":[`+strings.Repeat("{},", 1e6)+"{}]")}, comments, about),
	} {
		i := newImport(t, b, conn, "taskpro")
		i.ask("PUT", "/content", archive, 204)
		code := "no_export"
		if strings.HasPrefix(name, "too large") {
			code = "export_too_large"
		}
		if seen := i.run("check"); seen.Problem == nil || *seen.Problem != code {
			t.Errorf("%s: %+v", name, seen)
		}
	}

	// A private project does not become open through a word that nobody knows.
	odd := newImport(t, b, conn, "taskpro")
	odd.ask("PUT", "/content", pack(tasks, comments, entry{name: exports.AboutPart, text: strings.NewReplacer(`"workspace","default`, `"secret","default`, "contributor", "own_role").Replace(about.text)}), 204)
	odd.run("check")
	if seen := odd.run("start"); seen.State != "finished" || seen.Result.Created != 1 {
		t.Errorf("%+v", seen)
	}
	if got := value[string](t, conn, "select visibility || ' ' || default_role from projects where key = 'NEW'"); got != "private viewer" {
		t.Error(got)
	}

	// Words, days and numbers that no export has do not stop an import, and break nothing here.
	strange := newImport(t, b, conn, "taskpro")
	id := func(name string) string { return `"` + dbtest.ID(name) + `"` }
	strange.ask("PUT", "/content", pack(
		entry{name: exports.TasksPart, text: `{"id":` + id("a") + `,"project":"NEXT","number":2147483646,"title":"Strange","type":` + id("y") + `,"status":` + id("s") + `,"labels":[` + id("l") + `],"start":"0000-01-02","due":"0000-01-03",` +
			`"created":"0000-01-01T00:00:00Z","updated":"9999-12-31T23:00:00-14:00","completed":"9999-12-31T23:00:00-14:00","old_keys":["` + strings.Join(numbered(9000, "OLD-%d"), `","`) + `"]}`},
		entry{name: exports.CommentsPart, text: `{"id":` + id("c") + `,"task":` + id("a") + `,"body":"Said","created":"0000-01-01T00:00:00Z","edited":"9999-12-31T23:00:00-14:00"}`},
		entry{name: exports.AboutPart, text: `{"format":"taskpro-export","version":1,"task_types":[{"id":` + id("y") + `,"name":"Odd","color":"beige","icon":"<b>"}],"labels":[{"id":` + id("l") + `,"name":"Odd","color":"beige"}],
			"fields":[{"id":` + id("f") + `,"name":"Odd","kind":"odd"},{"id":` + id("g") + `,"name":"Choice","kind":"select","options":[{"id":"a","name":"A","color":"beige"}]}],
			"projects":[{"key":"1","name":"One"},{"key":"NEXT","name":"Next","visibility":"workspace","default_role":"contributor","fields":[` + id("f") + "," + id("g") + `],"statuses":[{"id":` + id("s") + `,"name":"Odd","category":"done","color":"beige"}]}]}`}), 204)
	seen := strange.see()
	for _, p := range seen.Mapping.Projects {
		if (p.From == "1") != (p.Key == "") {
			t.Errorf("%+v", p)
		}
	}
	seen.Options.Chosen = []string{"NEXT"}
	strange.set(seen.Options, seen.Mapping)
	if seen = strange.run("check"); seen.State != "ready" {
		t.Fatalf("%+v", seen)
	}
	if seen = strange.run("start"); seen.State != "finished" || seen.Result.Created != 1 || seen.Result.Comments != 1 || seen.Result.LeftOut != 0 {
		t.Errorf("%+v\n%s", seen, strange.problems())
	}
	if problems := strange.problems(); strings.Count(problems, " no_date ") < 4 {
		t.Error(problems)
	}
	if got := value[string](t, conn, `select concat_ws(' ', y.icon, y.color <> 'beige', t.created_at > now() - interval '1 hour', t.updated_at < now() + interval '1 hour', t.completed_at < now() + interval '1 hour', t.number,
		(select count(*) from custom_fields where name = 'Choice')) from tasks t join task_types y on y.id = t.type_id where t.title = 'Strange'`); got != "flag t t t t 1 1" {
		t.Error(got)
	}
	b.want("POST", inside+dbtest.One+"/tasks", `{"project_id":"`+seen.Mapping.Projects[0].ID.String()+`","title":"The next one"}`, 200, `-2"`)
}

func numbered(count int, form string) []string {
	all := make([]string, count)
	for n := range all {
		all[n] = fmt.Sprintf(form, n+1)
	}
	return all
}
