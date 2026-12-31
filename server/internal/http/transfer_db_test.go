package http

import (
	"encoding/json"
	"fmt"
	"maps"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/KevinPanchal2444/taskpro/server/internal/access"
	"github.com/KevinPanchal2444/taskpro/server/internal/db/dbtest"
)

func TestTransfer(t *testing.T) {
	as, conn := world(t, "http_transfer")
	path := inside + dbtest.One
	pman := as("pman") // manages open and priv
	top, below, deep, binned := dbtest.ID("topen"), dbtest.ID("uopen"), dbtest.ID("deep"), dbtest.ID("binned")
	open, priv := dbtest.ID("open"), dbtest.ID("priv")
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := conn.Exec(t.Context(), sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	// A tree of three levels with one in the bin, below a task that stays behind. "Review" exists only in the first project.
	exec("delete from events")
	exec("delete from task_watchers")
	exec("update tasks set parent_id = null")
	for i, id := range []string{deep, binned, dbtest.ID("above")} {
		exec("insert into tasks (id, workspace_id, project_id, number, type_id, status_id, title, rank, created_by) values ($1, $2, $3, $4, t.id('type one'), t.id('sopen'), 'New', $5, t.id('owner'))",
			id, dbtest.One, open, 500+i, fmt.Sprint("zz", i+1))
	}
	exec("insert into statuses (id, workspace_id, project_id, name, category, color, position) values (t.id('review'), $1, $2, 'Review', 'done', 'red', 9)", dbtest.One, open)
	exec("update tasks set parent_id = case id when $1 then t.id('above') when $2 then $1 else $2 end, status_id = case id when $3 then t.id('review') else status_id end where id in ($1, $2, $3, $4)", top, below, deep, binned)
	exec("update tasks set deleted_at = now() where id = $1", binned)
	// A value of a field that only the first project uses, somebody who cannot follow, a comment, and people it names.
	exec("insert into custom_fields (id, workspace_id, name, kind) values (t.id('only here'), $1, 'Only here', 'text')", dbtest.One)
	exec("insert into project_fields (workspace_id, project_id, field_id, position) values ($1, $2, t.id('only here'), 7)", dbtest.One, open)
	exec("update tasks set custom = jsonb_build_object(t.id('only here'), 'kept'), assignee_id = t.id('member') where id = $1", top)
	comment := value[string](t, conn, "insert into comments (workspace_id, project_id, task_id, author_id, body) values ($1, $2, $3, t.id('member2'), 'Ask [@](user:"+dbtest.ID("admin")+")') returning id::text", dbtest.One, open, below)
	keyOf := func(id string) string {
		return value[string](t, conn, "select p.key || '-' || t.number from tasks t join projects p on p.id = t.project_id where t.id = $1", id)
	}
	old := map[string]string{top: keyOf(top), below: keyOf(below), deep: keyOf(deep), binned: keyOf(binned)}

	// What would change.
	var before struct {
		Tasks        int
		Statuses     []newStatus
		HiddenFields []string `json:"hidden_fields"`
		LoseAccess   []struct {
			UserID    string `json:"user_id"`
			Concerned bool
		} `json:"lose_access"`
	}
	ask := `{"project_id":"` + priv + `","task_ids":["` + top + `","` + below + `"]}`
	if err := json.Unmarshal(pman.want("POST", path+"/tasks/transfer/preview", ask, 200, "").Body.Bytes(), &before); err != nil {
		t.Fatal(err)
	}
	concerned, others := []string{}, []string{}
	for _, who := range before.LoseAccess {
		if who.Concerned {
			concerned = append(concerned, who.UserID)
		} else {
			others = append(others, who.UserID)
		}
	}
	want := []string{dbtest.ID("admin"), dbtest.ID("member")}
	slices.Sort(want)
	if before.Tasks != 3 || !slices.Equal(before.HiddenFields, []string{dbtest.ID("only here")}) || !slices.Equal(concerned, want) ||
		!slices.Contains(others, dbtest.ID("member2")) || slices.Contains(others, dbtest.ID("pcon")) || slices.Contains(others, dbtest.ID("guest2")) {
		t.Errorf("%d tasks, fields %v, people %v and %v", before.Tasks, before.HiddenFields, concerned, others)
	}
	fits := map[string]string{}
	for _, s := range before.Statuses {
		fits[s.From.String()] = s.To.String()
	}
	if !maps.Equal(fits, map[string]string{dbtest.ID("sopen"): dbtest.ID("spriv"), dbtest.ID("review"): dbtest.ID("dpriv")}) {
		t.Errorf("the statuses become %v", fits)
	}
	if n := value[int](t, conn, "select count(*) from events"); n != 0 {
		t.Errorf("looking wrote %d events", n)
	}

	// All of them move in the same shape, only the task that stays behind loses one.
	moved := taskOf(t, pman.want("POST", path+"/tasks/"+top+"/transfer", `{"project_id":"`+priv+`"}`, 200, `"custom":{}`))
	if got := value[string](t, conn, `select string_agg(concat_ws(' ', case id when $1 then 'top' when $2 then 'below' when $3 then 'deep' else 'binned' end, project_id = $5, coalesce(parent_id = $1, false), coalesce(parent_id = $2, false),
		status_id = case id when $3 then t.id('dpriv') else t.id('spriv') end, completed_at is not null, deleted_at is not null), ', ' order by number) from tasks where id in ($1, $2, $3, $4)`, top, below, deep, binned, priv); got !=
		"top t f f t f f, below t t f t f f, deep t f t t t f, binned t f t t f t" {
		t.Errorf("they are now: %s", got)
	}
	if ranks := value[int](t, conn, "select count(distinct rank) from tasks where project_id = $1 and rank >= (select rank from tasks where id = $2)", priv, top); ranks != 4 {
		t.Errorf("%d places at the end of the other project, want 4", ranks)
	}
	if n := value[int](t, conn, "select count(*) from comments where id = $1 and project_id = $2", comment, priv); n != 1 {
		t.Error("the comment stayed behind")
	}
	for id, key := range old {
		if a := pman.want("GET", path+"/task-keys/"+key, "", 200, ""); taskOf(t, a).Key != keyOf(id) || keyOf(id) == key {
			t.Errorf("%s leads to %s, want %s", key, taskOf(t, a).Key, keyOf(id))
		}
	}
	pman.want("GET", path+"/search?q="+old[top], "", 200, top)
	as("member").want("GET", path+"/task-keys/"+old[top], "", 404, "") // the old key tells nothing to those who cannot follow
	if a := as("member").want("GET", path+"/search?q="+old[top], "", 200, ""); strings.Contains(a.Body.String(), top) {
		t.Errorf("the search tells %s", a.Body)
	}
	if got := value[string](t, conn, "select string_agg(concat_ws(' ', kind, project_id = $1, data ->> 'old_key', data ->> 'new_key', data ->> 'parent_id' = t.id('above')::text, data ? 'to_project_id'), ', ' order by seq) from events where task_id = $2", open, top); got !=
		"task.moved_out t t t, task.moved_in f "+old[top]+" "+moved.Key+" f" {
		t.Errorf("the events are %s", got)
	}
	if a := as("member").want("GET", path+"/changes?since=0", "", 200, "task.moved_out"); strings.Contains(a.Body.String(), "moved_in") || strings.Contains(a.Body.String(), moved.Key) {
		t.Errorf("somebody who cannot follow learns the new key: %s", a.Body)
	}

	// Again changes nothing, and an edit from before the move conflicts where it moved.
	pman.want("POST", path+"/tasks/"+top+"/transfer", `{"project_id":"`+priv+`"}`, 200, `"key":"`+moved.Key+`"`)
	pman.want("PATCH", path+"/tasks/"+top, `{"base_version":1,"changes":{"status_id":"`+dbtest.ID("dopen")+`"}}`, 409, `"field":"status_id","code":"conflict"`)
	pman.want("PATCH", path+"/tasks/"+top, `{"base_version":1,"changes":{"title":"Still me"}}`, 200, `Still me`)

	// Back, with a status that somebody has chosen: every value is there again, and all three keys work.
	pman.want("POST", path+"/tasks/"+top+"/transfer", `{"project_id":"`+open+`","statuses":[{"from":"`+dbtest.ID("spriv")+`","to":"`+dbtest.ID("spriv")+`"}]}`, 422, `"field":"statuses","code":"unknown"`)
	back := taskOf(t, pman.want("POST", path+"/tasks/"+top+"/transfer", `{"project_id":"`+open+`","statuses":[{"from":"`+dbtest.ID("spriv")+`","to":"`+dbtest.ID("review")+`"}]}`, 200,
		`"custom":{"`+dbtest.ID("only here")+`":"kept"}`))
	if n := value[int](t, conn, "select count(*) from tasks where id = $1 and status_id = t.id('review') and assignee_id = t.id('member')", top); n != 1 {
		t.Error("it came back with another status or without its assignee")
	}
	for _, key := range []string{old[top], moved.Key, back.Key} {
		as("member").want("GET", path+"/task-keys/"+key, "", 200, `"key":"`+back.Key+`"`)
	}

	// Several at once, also one that its parent takes along.
	pman.want("POST", path+"/tasks/bulk", some(`"transfer":{"project_id":"`+priv+`"}`, below, top, dbtest.ID("tpriv")), 200, `"seq"`)
	if n := value[int](t, conn, "select count(*) from tasks where project_id = $1 and (id = $2 and parent_id is null or id = $3 and parent_id = $2)", priv, top, below); n != 2 {
		t.Errorf("%d of the two tasks are where they belong", n)
	}
	pman.want("POST", path+"/tasks/bulk", some(`"transfer":{"project_id":"`+open+`"},"in_bin":true`, top), 422, `"field":"changes"`)

	// An old key that an older task has already stays with it.
	exec("insert into task_aliases (workspace_id, alias, project_id, task_id) values ($1, $2, $3, t.id('tpriv'))", dbtest.One, keyOf(top), priv)
	taken := keyOf(top)
	pman.want("POST", path+"/tasks/"+top+"/transfer", `{"project_id":"`+open+`"}`, 200, "")
	pman.want("GET", path+"/task-keys/"+taken, "", 200, `"id":"`+dbtest.ID("tpriv")+`"`)

	// More than one request can take along.
	exec("insert into tasks (workspace_id, project_id, number, type_id, status_id, parent_id, title, rank, created_by) select $1, $2, 2000 + n, t.id('type one'), t.id('sopen'), $3, 'Many', 'zzz' || lpad(n::text, 5, '0') || 'x', t.id('owner') from generate_series(1, 1000) n", dbtest.One, open, top)
	pman.want("POST", path+"/tasks/"+top+"/transfer", `{"project_id":"`+priv+`"}`, 422, `"code":"too_many"`)
}

// One needs the right to edit in the one project and to create in the other one.
func TestTransferRights(t *testing.T) {
	as, conn := world(t, "http_transfer_rights")
	if _, err := conn.Exec(t.Context(), "create table was as select id, project_id, number, status_id, parent_id, rank from tasks"); err != nil {
		t.Fatal(err)
	}
	projects := slices.Sorted(maps.Keys(dbtest.Projects))
	did := 0
	for _, from := range projects {
		for _, to := range projects {
			if from == to {
				continue // in TestEveryEndpointAsEveryPerson
			}
			for _, who := range append(slices.Sorted(maps.Keys(dbtest.People)), "mixed", "gone", "other") {
				expected := dbtest.Expected(who, access.TasksEdit, from)
				if dbtest.Projects[from].Deleted {
					expected = access.ErrHidden
				} else if expected == nil {
					expected = dbtest.Expected(who, access.TasksCreate, to)
				}
				status := map[error]int{nil: 200, access.ErrForbidden: 403, access.ErrHidden: 404}[expected]
				b := as(who)
				path, body := inside+dbtest.One+"/tasks/", `{"project_id":"`+dbtest.ID(to)+`"}`
				if a := b.send("POST", path+"transfer/preview", `{"task_ids":["`+dbtest.ID("t"+from)+`"],`+body[1:]); (a.Code == 200) != (status == 200) {
					t.Errorf("%s asks about %s to %s: %d %s", who, from, to, a.Code, a.Body)
				}
				if a := b.send("POST", path+dbtest.ID("t"+from)+"/transfer", body); a.Code != status {
					t.Errorf("%s moves from %s to %s: %d %s, want %d", who, from, to, a.Code, a.Body, status)
				}
				if status == 200 {
					did++
					if _, err := conn.Exec(t.Context(), "update tasks t set project_id = w.project_id, number = w.number, status_id = w.status_id, parent_id = w.parent_id, rank = w.rank from was w where w.id = t.id and w.project_id <> t.project_id"); err != nil {
						t.Fatal(err)
					}
				}
			}
		}
	}
	if did < 20 {
		t.Errorf("only %d moves were allowed: this proves little", did)
	}
}

// While a task goes to and fro, others write in it, move it, delete it and give it subtasks. Nothing of it is ever in two
// projects, and every event is about the project in which it happened.
func TestTransferAtTheSameMoment(t *testing.T) {
	as, conn := world(t, "http_transfer_at_once")
	path, top := inside+dbtest.One+"/tasks", dbtest.ID("topen")
	if _, err := conn.Exec(t.Context(), "delete from events; delete from task_links; insert into project_members (workspace_id, project_id, user_id, role) select '"+dbtest.One+"', t.id('priv'), t.id(n), 'manager' from unnest(array['member', 'member2', 'admin', 'owner']) n"); err != nil {
		t.Fatal(err)
	}
	var all sync.WaitGroup
	var lock sync.Mutex
	answers := map[string]map[int]int{}
	repeat := func(who, what string, do func(b *browser, n int) *httptest.ResponseRecorder) {
		b := as(who)
		all.Go(func() {
			for n := range 60 {
				a := do(b, n)
				lock.Lock()
				if answers[what] == nil {
					answers[what] = map[int]int{}
				}
				answers[what][a.Code]++
				lock.Unlock()
				if a.Code >= 500 && a.Code != 503 {
					t.Errorf("%s: %d %s", what, a.Code, a.Body)
				}
			}
		})
	}
	repeat("pman", "transfer", func(b *browser, n int) *httptest.ResponseRecorder {
		return b.send("POST", path+"/"+top+"/transfer", `{"project_id":"`+dbtest.ID([]string{"priv", "open"}[n%2])+`"}`)
	})
	repeat("member", "comment", func(b *browser, _ int) *httptest.ResponseRecorder {
		return b.send("POST", path+"/"+top+"/comments", `{"body":"New"}`)
	})
	repeat("member2", "place", func(b *browser, _ int) *httptest.ResponseRecorder {
		return b.send("POST", path+"/"+top+"/move", `{}`)
	})
	repeat("admin", "bin", func(b *browser, n int) *httptest.ResponseRecorder {
		if n%2 == 0 {
			return b.send("DELETE", path+"/"+top, "")
		}
		return b.send("POST", path+"/"+top+"/restore", "")
	})
	repeat("owner", "subtask", func(b *browser, n int) *httptest.ResponseRecorder {
		return b.send("POST", path, `{"project_id":"`+dbtest.ID([]string{"priv", "open"}[n%2])+`","title":"Sub","parent_id":"`+top+`"}`)
	})
	all.Wait()
	t.Log(answers)
	for what, codes := range answers {
		if codes[200] == 0 {
			t.Errorf("no %s went through: this proves nothing", what)
		}
	}
	if n := value[int](t, conn, "select count(*) from tasks s join tasks p on p.id = s.parent_id where s.project_id <> p.project_id"); n != 0 {
		t.Errorf("%d tasks are in another project than their parent", n)
	}
	// Between moving in and moving out, all events of a task name the project in which it is.
	if n := value[int](t, conn, `select count(*) from events e join lateral (select m.project_id from events m where m.task_id = e.task_id and m.kind in ('task.moved_in', 'task.created')
		and m.seq <= e.seq order by m.seq desc limit 1) last on true where e.project_id <> last.project_id`); n != 0 {
		t.Errorf("%d events are about the wrong project", n)
	}
}

// Each of these has read the project of the task and waits while the task leaves it. None may go on with the old project:
// its people would hear of a change that is no longer theirs, and the others would never hear of it.
func TestWaitingWhileATaskMoves(t *testing.T) {
	as, conn := world(t, "http_transfer_waiting")
	path, top, open := inside+dbtest.One, dbtest.ID("topen"), dbtest.ID("open")
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := conn.Exec(t.Context(), sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	comment := func(id string) string {
		exec("insert into comments (id, workspace_id, project_id, task_id, author_id, body) values (t.id($1), $2, $3, $4, t.id('pman'), 'Old')", id, dbtest.One, open, top)
		return path + "/comments/" + dbtest.ID(id)
	}
	exec("insert into files (id, workspace_id, project_id, task_id, uploaded_by, name, content_type, size_bytes, sha256, storage_key) values (t.id('moving'), $1, $2, $3, t.id('pman'), 'x', 'text/plain', 1, sha256('x'), 'moving')", dbtest.One, open, top)
	exec("insert into files (id, workspace_id, uploaded_by, name, content_type, size_bytes, sha256, storage_key) values (t.id('loose'), $1, t.id('pman'), 'x', 'text/plain', 1, sha256('x'), 'loose')", dbtest.One)
	for _, r := range []struct{ method, path, body string }{
		{"POST", path + "/tasks/" + top + "/move", `{}`},
		{"PATCH", path + "/tasks/" + top, `{"base_version":1,"changes":{"parent_id":null,"title":"Other"}}`},
		{"POST", path + "/tasks/bulk", some(`"changes":{"priority":4}`, top)},
		{"DELETE", path + "/tasks/" + top, ""},
		{"POST", path + "/tasks/" + top + "/transfer", `{"project_id":"` + dbtest.ID("priv") + `"}`},
		{"POST", path + "/tasks/" + top + "/comments", `{"body":"New"}`},
		{"POST", path + "/tasks/" + top + "/files", `{"file_ids":["` + dbtest.ID("loose") + `"]}`},
		{"PATCH", comment("changed"), `{"body":"New"}`},
		{"DELETE", comment("deleted"), ""},
		{"DELETE", path + "/files/" + dbtest.ID("moving"), ""},
	} {
		moving, err := conn.Begin(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		if _, err := moving.Exec(t.Context(), "select pg_advisory_xact_lock(hashtextextended('"+open+"', 0)); update tasks set project_id = t.id('priv'), status_id = t.id('spriv'), number = 900, parent_id = null where id = '"+top+"'"); err != nil {
			t.Fatal(err)
		}
		answer := make(chan *httptest.ResponseRecorder, 1)
		go func() { answer <- as("pman").send(r.method, r.path, r.body) }()
		for waiting := 0; waiting == 0; time.Sleep(10 * time.Millisecond) {
			if err := moving.QueryRow(t.Context(), "select count(*) from pg_locks where not granted").Scan(&waiting); err != nil {
				t.Fatal(err)
			}
			if len(answer) > 0 {
				t.Fatalf("%s %s did not wait: %s", r.method, r.path, (<-answer).Body)
			}
		}
		if err := moving.Commit(t.Context()); err != nil {
			t.Fatal(err)
		}
		if a := <-answer; a.Code != 503 || !strings.Contains(a.Body.String(), `"busy"`) {
			t.Errorf("%s %s: %d %s, want busy", r.method, r.path, a.Code, a.Body)
		}
		exec("update tasks set project_id = $1, status_id = t.id('sopen'), number = 1 where id = $2", open, top)
	}
}
