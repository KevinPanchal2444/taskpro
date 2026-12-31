package http

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/KevinPanchal2444/taskpro/server/internal/db/dbtest"
)

// some is the body of a request for these tasks. A task can have a version behind a colon.
func some(what string, tasks ...string) string {
	all := make([]string, len(tasks))
	for i, one := range tasks {
		id, version, has := strings.Cut(one, ":")
		all[i] = fmt.Sprintf(`{"id":%q}`, id)
		if has {
			all[i] = fmt.Sprintf(`{"id":%q,"version":%s}`, id, version)
		}
	}
	return `{"tasks":[` + strings.Join(all, ",") + `],` + what + `}`
}

func TestManyTasks(t *testing.T) {
	as, conn := world(t, "http_many")
	path := inside + dbtest.One + "/tasks"
	pman := as("pman") // manages open and priv, and only looks at look
	open, below, priv, look := dbtest.ID("topen"), dbtest.ID("uopen"), dbtest.ID("tpriv"), dbtest.ID("tlook")
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := conn.Exec(t.Context(), sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec("delete from events")
	changed := func(body string, want ...string) {
		t.Helper()
		var out struct{ Items []struct{ ID string } }
		if err := json.Unmarshal(pman.want("POST", path+"/bulk", body, 200, `"seq"`).Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, item := range out.Items {
			got = append(got, item.ID)
		}
		slices.Sort(got)
		slices.Sort(want)
		if !slices.Equal(got, want) {
			t.Errorf("%s changed %v, want %v", body, got, want)
		}
	}
	stateOf := func() string {
		return value[string](t, conn, "select string_agg(concat_ws(' ', id, version, priority, status_id, assignee_id, due_date, deleted_at is not null, (select count(*) from task_labels where task_id = tasks.id)), '; ' order by id) from tasks")
	}

	// In several projects at once, with one event for each task that really changes.
	label := value[string](t, conn, "select id::text from labels where workspace_id = $1 limit 1", dbtest.One)
	exec("delete from task_labels")
	exec("update tasks set priority = 3 where id = $1", below)
	changed(some(`"changes":{"priority":3,"due_date":"2027-03-01"}`, priv, open, open), priv, open)
	changed(some(`"changes":{"priority":3}`, priv, open, below))
	changed(some(`"changes":{"labels_add":["`+label+`"]}`, priv, below), priv, below)
	changed(some(`"changes":{"labels_remove":["`+label+`"]}`, priv, below, open), priv, below)
	if got := value[string](t, conn, "select string_agg(kind || ' ' || (select string_agg(k, '+' order by k) from jsonb_object_keys(data -> 'changes') k), ', ' order by seq) from events"); got !=
		"task.updated due_date+priority, task.updated due_date+priority, task.updated label_ids, task.updated label_ids, task.updated label_ids, task.updated label_ids" {
		t.Errorf("the events are %s", got)
	}

	// All or none.
	exec("update tasks set start_date = '2027-02-01' where id = $1", open)
	before := stateOf()
	key := value[string](t, conn, "select p.key || '-' || t.number from tasks t join projects p on p.id = t.project_id where t.id = $1", open)
	for _, c := range []struct {
		body   string
		status int
		part   string
	}{
		{some(`"changes":{"priority":1}`, priv, open, dbtest.ID("nothing")), 404, `"code":"not_found"`},
		{some(`"changes":{"priority":1}`, priv, open, dbtest.ID("tdele")), 404, `"code":"not_found"`},   // its project is in the bin
		{some(`"changes":{"priority":1}`, priv, open, dbtest.ID("ttheirs")), 404, `"code":"not_found"`}, // another workspace
		{some(`"changes":{"priority":1}`, priv, open, look), 403, `"code":"forbidden"`},
		{some(`"changes":{"priority":1}`, priv, dbtest.ID("tarch")), 403, `"code":"forbidden"`},
		{some(`"in_bin":true`, priv, open, look), 403, `"code":"forbidden"`},
		{some(`"changes":{"due_date":"2027-01-01"}`, priv, below, open), 422, key + `: The due date is before the start date`},
		{some(`"changes":{"status_id":"`+dbtest.ID("dpriv")+`"}`, priv, open), 422, `"field":"status_id","code":"unknown"`},
		{some(`"changes":{"assignee_id":"`+dbtest.ID("guest2")+`"}`, priv, open), 422, `"field":"assignee_id","code":"no_access"`},
		{some(`"changes":{"title":"The same"}`, priv, open), 422, `title`},
		{some(`"changes":{"priority":null}`, priv), 422, `"field":"priority"`},
		{some(`"changes":{"priority":1},"in_bin":true`, priv), 422, `"field":"changes"`},
		{`{"tasks":[{"id":"` + priv + `"}]}`, 422, `"field":"changes"`},
		{some(`"changes":{"priority":1}`), 422, `tasks`},
		{some(`"changes":{"priority":1}`, slices.Repeat([]string{priv}, 201)...), 422, `tasks`},
	} {
		pman.want("POST", path+"/bulk", c.body, c.status, c.part)
	}
	if after := stateOf(); after != before {
		t.Errorf("something has changed:\n%s\n%s", before, after)
	}

	// Taking a change back leaves out what somebody else has changed since, and what is gone.
	version := func(id string) string {
		return id + ":" + value[string](t, conn, "select version::text from tasks where id = $1", id)
	}
	changed(some(`"changes":{"priority":4}`, priv, open, below), priv, open, below)
	were := []string{version(priv), version(open), version(below), dbtest.ID("nothing") + ":7"}
	as("member").want("PATCH", path+"/"+open, `{"base_version":`+strings.Split(were[1], ":")[1]+`,"changes":{"title":"Mine"}}`, 200, "")
	pman.want("DELETE", path+"/"+below, "", 200, "")
	changed(some(`"changes":{"priority":3}`, were...), priv)
	if got := value[string](t, conn, "select string_agg(priority::text, ' ' order by title = 'Mine', deleted_at is null) from tasks where id = any($1::uuid[])", []string{priv, open, below}); got != "4 3 4" {
		t.Errorf("the priorities are %s", got)
	}
	exec("update tasks set deleted_at = null where id = $1", below)

	// Into the bin and back. A task below another one keeps its place, whichever of the two has the smaller id.
	for _, pair := range [][2]string{{open, below}, {below, open}} {
		exec("update tasks set parent_id = null")
		exec("update tasks set parent_id = $1 where id = $2", pair[0], pair[1])
		changed(some(`"in_bin":true`, priv, open, below), priv, pair[0])
		if n := value[int](t, conn, "select count(*) from tasks where deleted_at is not null and id = any($1::uuid[])", []string{priv, open, below}); n != 3 {
			t.Errorf("%d tasks are in the bin, want 3", n)
		}
		changed(some(`"in_bin":false`, priv, pair[0], pair[1]), priv, pair[0])
		if n := value[int](t, conn, "select count(*) from tasks where deleted_at is null and (id = $1 and parent_id = $2 or id = $2)", pair[1], pair[0]); n != 2 {
			t.Errorf("%d of the two tasks came back as they were", n)
		}
	}
}

// Two people change the same 200 tasks, while others edit, link, delete and write in them. Nobody waits in vain.
func TestManyTasksAtTheSameMoment(t *testing.T) {
	as, conn := world(t, "http_many_at_once")
	path := inside + dbtest.One + "/tasks"
	if _, err := conn.Exec(t.Context(), "insert into tasks (id, workspace_id, project_id, number, type_id, status_id, title, rank, created_by) select t.id('many ' || n), t.id('one'), t.id('open'), 1000 + n, t.id('type one'), t.id('sopen'), 'Many ' || n, 'z' || lpad(n::text, 3, '0') || 'x', t.id('owner') from generate_series(1, 200) n"); err != nil {
		t.Fatal(err)
	}
	ids := make([]string, 200)
	for i := range ids {
		ids[i] = dbtest.ID(fmt.Sprint("many ", i+1))
	}
	begun := time.Now()
	as("owner").want("POST", path+"/bulk", some(`"changes":{"priority":4}`, ids...), 200, "")
	t.Logf("200 tasks take %s", time.Since(begun).Round(time.Millisecond))

	// Somebody else has the project for six seconds, as when several such requests come together on a slow computer.
	holding, err := conn.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := holding.Exec(t.Context(), "select pg_advisory_xact_lock(hashtextextended($1, 0))", dbtest.ID("open")); err != nil {
		t.Fatal(err)
	}
	released := make(chan error, 1)
	time.AfterFunc(6*time.Second, func() { released <- holding.Rollback(context.Background()) })
	as("admin").want("POST", path+"/bulk", some(`"changes":{"priority":2}`, ids[:2]...), 200, "")
	if err := <-released; err != nil {
		t.Fatal(err)
	}

	backwards := slices.Clone(ids)
	slices.Reverse(backwards)
	var all sync.WaitGroup
	run := func(who string, times int, do func(b *browser, i int) *httptest.ResponseRecorder, fine ...int) {
		all.Go(func() {
			for i := range times {
				if a := do(as(who), i); a.Code != 200 && !slices.Contains(fine, a.Code) {
					t.Errorf("%s: %d %s", who, a.Code, a.Body)
				}
			}
		})
	}
	post := func(b *browser, at, body string) *httptest.ResponseRecorder { return b.send("POST", path+at, body) }
	run("owner", 5, func(b *browser, i int) *httptest.ResponseRecorder {
		return post(b, "/bulk", some(fmt.Sprintf(`"changes":{"priority":%d,"status_id":%q}`, i%5, dbtest.ID([]string{"sopen", "dopen"}[i%2])), ids...))
	}, 404)
	run("admin", 5, func(b *browser, i int) *httptest.ResponseRecorder {
		return post(b, "/bulk", some(fmt.Sprintf(`"changes":{"priority":%d,"due_date":"2027-03-%02d"}`, 4-i%5, i+1), backwards...))
	}, 404)
	run("pman", 60, func(b *browser, i int) *httptest.ResponseRecorder {
		return post(b, "/"+backwards[i*3]+"/links", fmt.Sprintf(`{"kind":"blocks","task_id":%q}`, ids[i]))
	}, 404, 422)
	run("member2", 60, func(b *browser, i int) *httptest.ResponseRecorder {
		return post(b, "/"+backwards[i*3]+"/move", fmt.Sprintf(`{"after_id":%q}`, ids[i]))
	}, 404)
	run("guest", 60, func(b *browser, i int) *httptest.ResponseRecorder {
		return post(b, "/"+ids[i*3]+"/comments", `{"body":"Hello"}`)
	}, 404)
	run("admin2", 10, func(b *browser, i int) *httptest.ResponseRecorder {
		return post(b, "/bulk", some(fmt.Sprintf(`"in_bin":%t`, i%2 == 0), ids[i*3:i*3+40]...))
	})
	all.Wait()
	if n := value[int](t, conn, "select count(distinct seq) - max(seq) + min(seq) from events where seq > 100"); n != 1 {
		t.Errorf("the numbers of the events have gaps: %d", n)
	}
}
