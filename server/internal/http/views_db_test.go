package http

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/KevinPanchal2444/taskpro/server/internal/db/dbtest"
)

func TestViews(t *testing.T) {
	as, conn := world(t, "http_views")
	path := inside + dbtest.One + "/views"
	if _, err := conn.Exec(t.Context(), "delete from views"); err != nil {
		t.Fatal(err)
	}
	of := func(project string) string {
		return fmt.Sprintf(`{"field":"project","op":"in","values":[%q]}`, dbtest.ID(project))
	}
	body := func(name, layout, project string, shared bool, filter ...string) string {
		in := ""
		if project != "" {
			in = fmt.Sprintf(`"project_id":%q,`, dbtest.ID(project))
		}
		return fmt.Sprintf(`{"name":%q,"layout":%q,%s"shared":%t,"query":{"filter":[%s],"sort":[],"columns":[]}}`, name, layout, in, shared, strings.Join(filter, ","))
	}
	save := func(who, body string) string {
		t.Helper()
		var made struct{ ID string }
		if err := json.Unmarshal(as(who).want("POST", path, body, 200, `"id"`).Body.Bytes(), &made); err != nil {
			t.Fatal(err)
		}
		return made.ID
	}
	sees := func(who string, want ...string) {
		t.Helper()
		var list struct{ Items []struct{ Name string } }
		if err := json.Unmarshal(as(who).want("GET", path, "", 200, "").Body.Bytes(), &list); err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, v := range list.Items {
			got = append(got, v.Name)
		}
		if !slices.Equal(got, want) {
			t.Errorf("%s sees %q, want %q", who, got, want)
		}
	}

	// Who sees what: private, with a project, with the workspace.
	mine := save("member", body(" Mine ", "list", "", false, `{"field":"assignee","op":"in","values":["me"]}`, `{"field":"due_date","op":"before","values":["today+7"]}`))
	open := save("member", body("Open board", "board", "open", true, of("open")))
	secret := save("pman", body("Secret", "calendar", "priv", true, of("priv")))
	team := save("member", body("Team", "list", "", true, of("priv"))) // names a project that this person cannot see
	wantEvents(t, conn, "member view.changed person member web", "member view.changed project web", "pman view.changed project web", "member view.changed members web")
	sees("member", "Mine", "Open board", "Team")
	sees("member2", "Open board", "Team")
	sees("pcom", "Open board", "Secret", "Team")
	sees("guest", "Open board", "Secret") // no member, but in both projects
	sees("guest2")
	as("other").want("GET", path, "", 404, `"not_found"`)
	// What stands for the reader and their day is stored as it is.
	as("member").want("GET", path, "", 200, `"name":"Mine","layout":"list","project_id":null,"owner_id":"`+dbtest.ID("member")+
		`","shared":false,"query":{"filter":[{"field":"assignee","op":"in","values":["me"]},{"field":"due_date","op":"before","values":["today+7"]}],"sort":[],"columns":[],"finished":false}`)

	// Only its owner changes one. For everybody else it is not there, whether they see it or not.
	for _, who := range []string{"owner", "member2", "guest"} {
		for _, id := range []string{mine, open} {
			as(who).want("PATCH", path+"/"+id, `{"name":"Taken"}`, 404, `"not_found"`)
			as(who).want("DELETE", path+"/"+id, "", 404, `"not_found"`)
		}
	}

	for _, c := range []struct {
		who, body string
		status    int
		part      string
	}{
		{"member", body(" ", "list", "", false), 422, `"field":"name","code":"invalid"`},
		{"member", body(strings.Repeat("a", 81), "list", "", false), 422, `"field":"name"`},
		{"member", body("V", "table", "", false), 422, `"field":"layout"`},
		{"member", body("V", "board", "", false), 422, `"field":"layout","code":"needs_project"`},
		{"member", body("V", "list", "open", false), 422, `"filter_invalid","errors":[{"field":"filter","code":"needs_project"`},
		{"member", body("V", "list", "open", false, of("look")), 422, `"field":"filter","code":"needs_project"`},
		{"member", body("V", "list", "", false, `{"field":"weather","op":"in","values":["x"]}`), 422, `"field":"filter[0].field","code":"unknown"`},
		{"member", body("V", "list", "", false, `{"field":"text","op":"contains","values":["`+strings.Repeat("a", 201)+`"]}`), 422, `"filter[0].values"`},
		{"member", strings.Replace(body("V", "list", "", false), `"sort":[]`, `"sort":[{"field":"rank","direction":"asc"}]`, 1), 422, `"field":"sort[0].field","code":"needs_project"`},
		{"member", strings.Replace(body("V", "list", "", false), `"columns":[]`, `"columns":["password"]`, 1), 422, `columns`},
		{"member", body("V", "list", "priv", false, of("priv")), 403, `"forbidden"`},     // not theirs to see
		{"member", body("V", "list", "theirs", false, of("theirs")), 403, `"forbidden"`}, // the same answer as for one that does not exist
		{"member", body("V", "list", "nothing", false, of("nothing")), 403, `"forbidden"`},
		{"guest", body("V", "list", "", true), 403, `"forbidden"`}, // guests share with projects only
		{"newcomer", body("V", "list", "", false), 403, `"forbidden"`},
	} {
		as(c.who).want("POST", path, c.body, c.status, c.part)
	}

	// Changing: what is not sent stays, nothing changed tells nobody, and whoever loses a view hears of it.
	member := as("member")
	member.want("PATCH", path+"/"+mine, `{"name":"Mine","query":{"filter":[{"field":"assignee","op":"in","values":["me"]},{"field":"due_date","op":"before","values":["today+7"]}],"sort":[],"columns":[]}}`, 204, "")
	member.want("PATCH", path+"/"+mine, `{"name":null}`, 422, `"field":"name","code":"required"`)
	member.want("PATCH", path+"/"+mine, `{"layout":"board"}`, 422, `"field":"layout","code":"needs_project"`)
	member.want("PATCH", path+"/"+open, `{"query":{"filter":[],"sort":[],"columns":[]}}`, 422, `"field":"filter","code":"needs_project"`)
	member.want("PATCH", path+"/"+mine, `{"query":{"filter":[],"sort":[{"field":"due_date","direction":"asc"}],"columns":["key","title"]}}`, 204, "")
	member.want("PATCH", path+"/"+open, `{"shared":false}`, 204, "")
	member.want("PATCH", path+"/"+open, `{"name":"Mine too"}`, 204, "")
	wantEvents(t, conn, "member view.changed person member web", "member view.changed project web", "member view.changed person member web")
	member.want("GET", path, "", 200, `"query":{"filter":[],"sort":[{"field":"due_date","direction":"asc"}],"columns":["key","title"],"finished":false}`)
	member.want("PATCH", path+"/"+open, `{"query":{"filter":[`+of("open")+`],"sort":[],"columns":[],"finished":true}}`, 204, "")
	member.want("GET", path, "", 200, `"columns":[],"finished":true}`)
	sees("member", "Mine", "Mine too", "Team")
	sees("member2", "Team")

	// Without the project, its views go for the others. The owner keeps an own one, but cannot change it.
	as("pman").want("PUT", inside+dbtest.One+"/projects/"+dbtest.ID("priv")+"/members/"+dbtest.ID("member2"), `{"role":"viewer"}`, 204, "")
	sees("member2", "Secret", "Team")
	theirs := save("member2", body("Theirs", "list", "priv", true, of("priv")))
	as("pman").want("DELETE", inside+dbtest.One+"/projects/"+dbtest.ID("priv")+"/members/"+dbtest.ID("member2"), "", 204, "")
	sees("member2", "Team", "Theirs")
	as("member2").want("PATCH", path+"/"+theirs, `{"name":"Still theirs"}`, 403, `"forbidden"`)
	as("member2").want("DELETE", path+"/"+theirs, "", 204, "")
	if got := value[string](t, conn, "select audience || ' ' || (project_id is null) from events order by seq desc limit 1"); got != "person true" {
		t.Errorf("the delete of a view in a lost project tells %s", got)
	}
	as("pman").want("DELETE", path+"/"+secret, "", 204, "")
	member.want("DELETE", path+"/"+team, "", 204, "")
	member.want("DELETE", path+"/"+team, "", 404, `"not_found"`)
	sees("pcom")

	if _, err := conn.Exec(t.Context(), "insert into views (workspace_id, owner_id, name, layout, query) select $1, $2, 'V' || n, 'list', '{}' from generate_series(1, 98) n", dbtest.One, dbtest.ID("member")); err != nil {
		t.Fatal(err)
	}
	member.want("POST", path, body("One more", "list", "", false), 422, `"field":"name","code":"too_many"`)
}

// A manager shares a view, and a guest who opens it gets only the tasks that they may see anyway.
func TestSharedViewShowsOnlyOnesOwnTasks(t *testing.T) {
	as, _ := world(t, "http_views_guest")
	path := inside + dbtest.One
	query := fmt.Sprintf(`"filter":[{"field":"project","op":"in","values":[%q]},{"field":"parent","op":"empty"}]`, dbtest.ID("priv"))
	as("pman").want("POST", path+"/views", fmt.Sprintf(`{"name":"All","layout":"list","project_id":%q,"shared":true,"query":{%s,"sort":[],"columns":[]}}`, dbtest.ID("priv"), query), 200, "")
	as("guest").want("GET", path+"/views", "", 200, `"name":"All"`)
	as("guest").want("POST", path+"/tasks/query", `{`+query+`,"count":true}`, 200, `"count":2`)
	if a := as("guest2").want("GET", path+"/views", "", 200, ""); strings.Contains(a.Body.String(), "All") {
		t.Errorf("somebody outside of the project sees its view: %s", a.Body)
	}
	as("guest2").want("POST", path+"/tasks/query", `{`+query+`,"count":true}`, 200, `"items":[]`)
}
