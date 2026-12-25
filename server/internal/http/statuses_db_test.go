package http

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/KevinPanchal2444/taskpro/server/internal/db/dbtest"
)

func TestStatuses(t *testing.T) {
	as, conn := world(t, "http_statuses")
	path := inside + dbtest.One
	pman, project := as("pman"), path+"/projects/"+dbtest.ID("open")
	todo, done := dbtest.ID("sopen"), dbtest.ID("dopen")
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := conn.Exec(t.Context(), sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	// 40 more tasks, half of them done, some in the bin.
	exec(`insert into tasks (workspace_id, project_id, number, type_id, status_id, title, rank, created_by, deleted_at)
		select workspace_id, project_id, 1000 + n, type_id, case when n % 2 = 0 then $1::uuid else $2::uuid end, 'T', 'V', created_by, case when n % 5 = 0 then now() end
		from tasks, generate_series(1, 40) n where id = $3`, todo, done, dbtest.ID("topen"))
	recount := func(when string) {
		t.Helper()
		if n := value[int](t, conn, `select count(*) from tasks t join statuses s on s.id = t.status_id
			where (t.completed_at is not null) <> (s.category in ('done', 'cancelled'))`); n != 0 {
			t.Errorf("%s: %d tasks count wrong", when, n)
		}
	}
	versions := func() string {
		return value[string](t, conn, "select sum(version) || ' ' || max(updated_at) from tasks where project_id = $1", dbtest.ID("open"))
	}
	recount("at the start")

	var added struct {
		ID       string
		Position int
	}
	for _, c := range []struct {
		body   string
		status int
		part   string
	}{
		{`{"name":" ","category":"todo","color":"red"}`, 422, `"field":"name","code":"invalid"`},
		{`{"name":"` + strings.Repeat("a", 41) + `","category":"todo","color":"red"}`, 422, `"field":"name","code":"invalid"`},
		{`{"name":"Review","category":"later","color":"red"}`, 422, `"field":"category"`},
		{`{"name":"Review","category":"todo","color":"#fff"}`, 422, `"field":"color"`},
		{`{"name":"DONE","category":"done","color":"red"}`, 409, `"field":"name","code":"taken"`},
	} {
		pman.want("POST", project+"/statuses", c.body, c.status, c.part)
	}
	if err := json.Unmarshal(pman.want("POST", project+"/statuses", `{"name":" Review ","category":"in_progress","color":"amber"}`, 200, `"name":"Review"`).Body.Bytes(), &added); err != nil {
		t.Fatal(err)
	}
	review := path + "/statuses/" + added.ID
	wantEvents(t, conn, `pman status.created project web `+fmt.Sprintf(`{"name": "Review", "color": "amber", "category": "in_progress", "position": %d}`, added.Position))

	// A new order names each status once.
	order := func(ids ...string) string { return `{"ids":["` + strings.Join(ids, `","`) + `"]}` }
	for _, wrong := range []string{order(added.ID), order(added.ID, todo, todo), order(added.ID, todo, done, dbtest.ID("spriv")), order(added.ID, todo, dbtest.ID("spriv"))} {
		pman.want("PUT", project+"/statuses/order", wrong, 422, `"field":"ids","code":"incomplete"`)
	}
	pman.want("PUT", project+"/statuses/order", order(added.ID, todo, done), 204, "")
	if got := value[string](t, conn, "select string_agg(name || position, ' ' order by position) from statuses where project_id = $1", dbtest.ID("open")); got != "Review1 Open2 Done3" {
		t.Errorf("the order is %s", got)
	}

	// Another category decides again which tasks count as done, and is no edit of them.
	before := versions()
	for _, category := range []string{"done", "cancelled", "backlog", "in_progress", "cancelled", "todo"} {
		pman.want("PATCH", path+"/statuses/"+todo, `{"category":"`+category+`"}`, 204, "")
		recount(category)
	}
	pman.want("PATCH", path+"/statuses/"+done, `{"category":"backlog"}`, 204, "")
	recount("done is backlog")
	pman.want("PATCH", path+"/statuses/"+done, `{"category":"done"}`, 204, "")
	recount("done is done again")
	if after := versions(); after != before {
		t.Errorf("versions and times %s, want %s", after, before)
	}
	pman.want("PATCH", review, `{"name":"Check","color":"amber"}`, 204, "")
	wantEvents(t, conn, `pman status.updated project web {"changes": {"name": ["Review", "Check"]}}`)
	pman.want("PATCH", review, `{"name":"open"}`, 409, `"field":"name","code":"taken"`)
	pman.want("PATCH", review, `{"name":"check"}`, 204, "") // its own
	pman.want("PATCH", review, `{"category":null}`, 422, `"field":"category","code":"required"`)

	pman.want("DELETE", path+"/statuses/"+todo, "", 409, `"message":"Tasks with this status: 22, those in the bin included`)
	for _, wrong := range []string{todo, dbtest.ID("dpriv"), dbtest.ID("nothing")} {
		pman.want("DELETE", path+"/statuses/"+todo+"?move_to="+wrong, "", 422, `"field":"move_to","code":"unknown"`)
	}
	pman.want("DELETE", path+"/statuses/"+todo+"?move_to=x", "", 422, `"field":"move_to"`)
	pman.want("DELETE", path+"/statuses/"+todo+"?move_to="+done, "", 204, "")
	recount("moved to done")
	wantEvents(t, conn, `pman status.deleted project web {"moved_to": "`+done+`"}`)
	if versions() == before {
		t.Error("the tasks have another status and still their old version")
	}
	pman.want("DELETE", path+"/statuses/"+todo, "", 404, `"not_found"`)
	pman.want("DELETE", review+"?move_to="+done, "", 204, "") // has no tasks
	wantEvents(t, conn, `pman status.deleted project web {"moved_to": null}`)
	pman.want("DELETE", path+"/statuses/"+done, "", 422, `"field":"id","code":"last"`)

	for i := range 29 {
		pman.want("POST", project+"/statuses", fmt.Sprintf(`{"name":"S%d","category":"todo","color":"red"}`, i), 200, "")
	}
	pman.want("POST", project+"/statuses", `{"name":"One more","category":"todo","color":"red"}`, 422, `"code":"too_many"`)
}

// Somebody gives a task a status at the moment in which another person makes that status count as done, or deletes it.
func TestStatusesWhileTasksMove(t *testing.T) {
	as, conn := world(t, "http_statuses_race")
	pman, path := as("pman"), inside+dbtest.One+"/statuses/"
	todo, done, task := dbtest.ID("sopen"), dbtest.ID("dopen"), dbtest.ID("topen")
	pman.want("POST", inside+dbtest.One+"/projects/"+dbtest.ID("open")+"/statuses", `{"name":"Review","category":"in_progress","color":"amber"}`, 200, "")
	review := value[string](t, conn, "select id::text from statuses where name = 'Review'")
	for _, c := range []struct{ method, path, body, want string }{
		{"PATCH", review, `{"category":"done"}`, "Review done true"},
		{"DELETE", review + "?move_to=" + done, "", "Done done true"},
	} {
		tx, err := conn.Begin(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		if _, err := tx.Exec(t.Context(), "update tasks set status_id = $1 where id = $2", review, task); err != nil {
			t.Fatal(err)
		}
		answer := make(chan int)
		go func() { answer <- pman.send(c.method, path+c.path, c.body).Code }()
		select {
		case code := <-answer:
			t.Fatalf("%s did not wait for the task: %d", c.method, code)
		case <-time.After(500 * time.Millisecond):
		}
		if err := tx.Commit(context.WithoutCancel(t.Context())); err != nil {
			t.Fatal(err)
		}
		if code := <-answer; code != 204 {
			t.Errorf("%s after the task: %d", c.method, code)
		}
		if got := value[string](t, conn, "select s.name || ' ' || s.category || ' ' || (t.completed_at is not null) from tasks t join statuses s on s.id = t.status_id where t.id = $1", task); got != c.want {
			t.Errorf("%s: the task is %s, want %s", c.method, got, c.want)
		}
		if _, err := conn.Exec(t.Context(), "update tasks set status_id = $1 where id = $2", todo, task); err != nil {
			t.Fatal(err)
		}
	}
}
