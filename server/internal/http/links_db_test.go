package http

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/KevinPanchal2444/taskpro/server/internal/db/dbtest"
)

// Whoever sees only one of two linked tasks learns of the link nowhere, from neither side.
func TestLinks(t *testing.T) {
	as, conn := world(t, "http_task_links")
	path := inside + dbtest.One
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := conn.Exec(t.Context(), sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec("delete from task_links; delete from events where kind = 'task.linked'")
	both := as("pman")
	link := func(who *browser, task, kind, other string, status int, part string) {
		t.Helper()
		who.want("POST", path+"/tasks/"+dbtest.ID(task)+"/links", `{"kind":"`+kind+`","task_id":"`+dbtest.ID(other)+`"}`, status, part)
	}
	type shown struct {
		Blocked   bool
		BlockedBy []string `json:"blocked_by"`
		Links     []struct {
			ID, Kind string
			Task     struct{ ID string }
		}
	}
	look := func(who *browser, task string) (s shown) {
		t.Helper()
		if err := json.Unmarshal(who.want("GET", path+"/tasks/"+dbtest.ID(task), "", 200, "").Body.Bytes(), &s); err != nil {
			t.Fatal(err)
		}
		return s
	}
	says := func(who *browser, task string, blocked bool, blockedBy []string, links ...string) {
		t.Helper()
		s := look(who, task)
		var got []string
		for _, l := range s.Links {
			got = append(got, l.Kind+" "+l.Task.ID)
		}
		for i, l := range links {
			kind, other, _ := strings.Cut(l, " ")
			links[i] = kind + " " + dbtest.ID(other)
		}
		for i, b := range blockedBy {
			blockedBy[i] = dbtest.ID(b)
		}
		if s.Blocked != blocked || !slices.Equal(s.BlockedBy, blockedBy) || !slices.Equal(got, links) {
			t.Errorf("%s: blocked %v by %v, links %v; want %v %v %v", task, s.Blocked, s.BlockedBy, got, blocked, blockedBy, links)
		}
	}

	// Each kind looks turned around from the other end.
	link(both, "topen", "blocked_by", "tpriv", 200, `"kind":"blocked_by"`)
	link(both, "topen", "duplicates", "uopen", 200, "")
	link(both, "topen", "relates", "uopen", 200, "")
	says(both, "topen", true, []string{"tpriv"}, "blocked_by tpriv", "duplicates uopen", "relates uopen")
	says(both, "tpriv", false, []string{}, "blocks topen")
	says(both, "uopen", false, []string{}, "duplicated_by topen", "relates topen")
	link(both, "topen", "relates", "topen", 422, `"field":"task_id","code":"self"`)
	for _, kind := range []string{"blocks", "blocked_by"} {
		link(both, "topen", kind, "tpriv", 409, `"field":"task_id","code":"taken"`)
		link(both, "tpriv", kind, "topen", 409, `"field":"task_id","code":"taken"`)
	}
	link(both, "topen", "relates", "nothing", 422, `"field":"task_id","code":"unknown"`)
	link(both, "topen", "relates", "theirs", 422, `"field":"task_id","code":"unknown"`) // another workspace
	link(both, "topen", "hates", "tpriv", 422, `"field":"kind"`)
	if n := value[int](t, conn, "select count(*) from tasks where version > 1"); n > 0 {
		t.Errorf("a link has changed the version of %d tasks", n)
	}

	// member sees only the open project, and gman only the private one.
	member, inPriv := as("member"), as("gman")
	member.want("GET", path+"/tasks/"+dbtest.ID("tpriv"), "", 404, "")
	inPriv.want("GET", path+"/tasks/"+dbtest.ID("topen"), "", 404, "")
	says(member, "topen", false, []string{}, "duplicates uopen", "relates uopen")
	says(inPriv, "tpriv", false, []string{})
	id := look(both, "tpriv").Links[0].ID
	for _, side := range []struct {
		who           *browser
		own, hidden   string
		project, kind string
	}{{member, "topen", "tpriv", "open", "blocks"}, {inPriv, "tpriv", "topen", "priv", "blocked_by"}} {
		for what, request := range map[string][3]string{
			"the task":    {"GET", "/tasks/" + dbtest.ID(side.own), ""},
			"its history": {"GET", "/tasks/" + dbtest.ID(side.own) + "/history", ""},
			"the feed":    {"GET", "/changes?since=100", ""},
			"a list":      {"POST", "/tasks/query", `{}`},
			"tasks":       {"POST", "/tasks/read", `{"ids":["` + dbtest.ID(side.own) + `"]}`},
			"a board":     {"POST", "/tasks/board", `{"project_id":"` + dbtest.ID(side.project) + `"}`},
		} {
			if a := side.who.want(request[0], path+request[1], request[2], 200, ""); strings.Contains(a.Body.String(), dbtest.ID(side.hidden)) || strings.Contains(a.Body.String(), id) || strings.Contains(a.Body.String(), `"blocked":true`) {
				t.Errorf("%s reveals the hidden end of %s: %s", what, side.own, a.Body)
			}
		}
		side.who.want("DELETE", path+"/links/"+id, "", 404, "")
		// The same answer whether the hidden task is linked already or not, or does not exist.
		link(side.who, side.own, side.kind, side.hidden, 422, `"field":"task_id","code":"unknown"`)
		link(side.who, side.own, "relates", side.hidden, 422, `"field":"task_id","code":"unknown"`)
	}
	if a := both.want("GET", path+"/tasks/"+dbtest.ID("topen")+"/history", "", 200, `"kind":"blocked_by"`); !strings.Contains(a.Body.String(), `"other_key"`) {
		t.Errorf("the history does not name the other task: %s", a.Body)
	}

	// Editing one end and reading the other is enough, for adding and for removing.
	exec("insert into project_members (workspace_id, project_id, user_id, role) values ($1, $2, $3, 'viewer')", dbtest.One, dbtest.ID("priv"), dbtest.ID("member"))
	link(member, "upriv", "relates", "uopen", 200, "")
	link(member, "upriv", "relates", "tpriv", 403, `"code":"forbidden"`)
	member.want("DELETE", path+"/links/"+look(member, "upriv").Links[0].ID, "", 204, "")
	says(member, "topen", true, []string{"tpriv"}, "blocked_by tpriv", "duplicates uopen", "relates uopen")

	// What is finished or in the bin blocks nothing, and comes back.
	exec("update tasks set status_id = $1 where id = $2", dbtest.ID("dpriv"), dbtest.ID("tpriv"))
	says(member, "topen", false, []string{"tpriv"}, "blocked_by tpriv", "duplicates uopen", "relates uopen")
	exec("update tasks set status_id = $1, deleted_at = now() where id = $2", dbtest.ID("spriv"), dbtest.ID("tpriv"))
	says(member, "topen", false, []string{"tpriv"}, "duplicates uopen", "relates uopen")
	link(both, "topen", "relates", "tpriv", 422, `"code":"unknown"`)
	exec("update tasks set deleted_at = null where id = $1", dbtest.ID("tpriv"))
	both.want("DELETE", path+"/links/"+id, "", 204, "")
	both.want("DELETE", path+"/links/"+id, "", 404, "")
	says(both, "topen", false, []string{}, "duplicates uopen", "relates uopen")
}

func TestTypes(t *testing.T) {
	as, conn := world(t, "http_types")
	path := inside + dbtest.One + "/task-types"
	admin := as("admin")
	add := func(name string) string {
		t.Helper()
		var made struct{ ID string }
		if err := json.Unmarshal(admin.want("POST", path, `{"name":"`+name+`","icon":"flag","color":"red"}`, 200, `"icon":"flag"`).Body.Bytes(), &made); err != nil {
			t.Fatal(err)
		}
		return made.ID
	}
	names := func(want string) {
		t.Helper()
		if got := value[string](t, conn, "select string_agg(name || case when is_default then '*' else '' end || case when archived_at is null then '' else '-' end, ' ' order by position, id) from task_types where workspace_id = $1", dbtest.One); got != want {
			t.Errorf("the types are %s, want %s", got, want)
		}
	}
	first, bug, idea := dbtest.ID("type one"), add(" Bug "), add("Idea")
	names("Task* Bug Idea")
	for _, c := range []struct {
		method, path, body string
		status             int
		part               string
	}{
		{"POST", "", `{"name":"bug","icon":"bug","color":"red"}`, 409, `"field":"name","code":"taken"`},
		{"POST", "", `{"name":" ","icon":"bug","color":"red"}`, 422, `"field":"name","code":"invalid"`},
		{"POST", "", `{"name":"X","icon":"skull","color":"red"}`, 422, `icon`},
		{"POST", "", `{"name":"X","icon":"bug","color":"#f00"}`, 422, `color`},
		{"PATCH", "/" + bug, `{"name":"IDEA"}`, 409, `"code":"taken"`},
		{"PATCH", "/" + bug, `{"position":0}`, 422, `position`},
		{"PATCH", "/" + first, `{"archived":true}`, 422, `"field":"archived","code":"is_default"`},
		{"PATCH", "/" + first, `{"is_default":false}`, 422, `"field":"is_default","code":"needed"`},
		{"PATCH", "/" + bug, `{"is_default":true,"archived":true}`, 422, `"field":"archived","code":"is_default"`},
		{"PATCH", "/" + dbtest.ID("type two"), `{"name":"Mine"}`, 404, ""},
		{"PATCH", "/" + bug, `{"name":"Bug"}`, 204, ""}, // as it is
	} {
		admin.want(c.method, path+c.path, c.body, c.status, c.part)
	}
	names("Task* Bug Idea")
	admin.want("PATCH", path+"/"+idea, `{"position":1,"is_default":true,"icon":"lightbulb"}`, 204, "")
	names("Idea* Task Bug")
	admin.want("PATCH", path+"/"+first, `{"archived":true}`, 204, "")
	admin.want("PATCH", path+"/"+bug, `{"position":1}`, 204, "")
	names("Bug Idea* Task-")

	// Old tasks keep an archived type, and new ones cannot get it.
	member := as("member")
	member.want("GET", inside+dbtest.One+"/tasks/"+dbtest.ID("topen"), "", 200, `"type_id":"`+first+`"`)
	task := func(more string) string {
		return `{"project_id":"` + dbtest.ID("open") + `","title":"New"` + more + `}`
	}
	member.want("POST", inside+dbtest.One+"/tasks", task(`,"type_id":"`+first+`"`), 422, `"field":"type_id","code":"unknown"`)
	member.want("POST", inside+dbtest.One+"/tasks", task(""), 200, `"type_id":"`+idea+`"`)
	add("Task") // the name is free again
	admin.want("PATCH", path+"/"+first, `{"archived":false}`, 409, `"code":"taken"`)

	// At most 30, also when an archived one comes back.
	if _, err := conn.Exec(t.Context(), "insert into task_types (workspace_id, name, icon, color, position) select $1, 'n' || n, 'check', 'red', 9 from generate_series(1, 27) n", dbtest.One); err != nil {
		t.Fatal(err)
	}
	admin.want("POST", path, `{"name":"One more","icon":"bug","color":"red"}`, 422, `"code":"too_many"`)
	admin.want("PATCH", path+"/"+first, `{"archived":false,"name":"Old"}`, 422, `"code":"too_many"`)
	admin.want("PATCH", path+"/"+bug, `{"color":"pink"}`, 204, "")
	member.want("POST", path, `{"name":"Mine","icon":"bug","color":"red"}`, 403, "")
}
