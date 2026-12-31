package http

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/KevinPanchal2444/taskpro/server/internal/db/dbtest"
)

func TestFields(t *testing.T) {
	as, conn := world(t, "http_fields")
	path := inside + dbtest.One
	admin, pman, member, guest := as("admin"), as("pman"), as("member"), as("guest")
	open := path + "/projects/" + dbtest.ID("open")
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := conn.Exec(t.Context(), sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	version := func() int { return value[int](t, conn, "select version from tasks where id = $1", dbtest.ID("topen")) }
	add := func(name, kind, options string) string {
		t.Helper()
		var f struct{ ID string }
		if err := json.Unmarshal(admin.want("POST", path+"/fields", fmt.Sprintf(`{"name":%q,"kind":%q%s}`, name, kind, options), 200, `"kind":"`+kind+`"`).Body.Bytes(), &f); err != nil {
			t.Fatal(err)
		}
		return f.ID
	}
	const colours = `"options":[{"name":" Red ","color":"red"},{"name":"Blue","color":"blue"},{"name":"Green","color":"green"}]`

	for _, c := range []struct {
		body   string
		status int
		part   string
	}{
		{`{"name":" ","kind":"text"}`, 422, `"field":"name","code":"invalid"`},
		{`{"name":"` + strings.Repeat("a", 61) + `","kind":"text"}`, 422, `"field":"name","code":"invalid"`},
		{`{"name":"A","kind":"money"}`, 422, `"field":"kind"`},
		{`{"name":"A","kind":"text",` + colours + `}`, 422, `"field":"options","code":"invalid"`},
		{`{"name":"A","kind":"select","options":[{"name":"X","color":"red"},{"name":"x","color":"red"}]}`, 422, `"field":"options[1].name","code":"taken"`},
		{`{"name":"A","kind":"select","options":[{"id":"o7","name":"X","color":"red"}]}`, 422, `"field":"options[0].id","code":"unknown"`},
		{`{"name":"A","kind":"select","options":[{"name":"X","color":"#fff"}]}`, 422, `color`},
	} {
		admin.want("POST", path+"/fields", c.body, c.status, c.part)
	}
	ids := map[string]string{}
	for _, kind := range []string{"text", "number", "date", "checkbox", "url", "person"} {
		ids[kind] = add("My "+kind, kind, "")
	}
	ids["select"], ids["multi_select"] = add("Colour", "select", ","+colours), add("Colours", "multi_select", ","+colours)
	admin.want("POST", path+"/fields", `{"name":"COLOUR","kind":"text"}`, 409, `"field":"name","code":"taken"`)
	admin.want("GET", path+"/fields", "", 200, `"kind":"select","options":[{"id":"o1","name":"Red","color":"red","archived":false},{"id":"o2","name":"Blue"`)

	// A project uses a field, or not. The task shows a value only as long as it does.
	custom := func(kind, value string) string {
		return fmt.Sprintf(`{"base_version":%d,"changes":{"custom":{%q:%s}}}`, version(), ids[kind], value)
	}
	task := path + "/tasks/" + dbtest.ID("topen")
	member.want("PATCH", task, custom("text", `"x"`), 422, `"field":"custom:`+ids["text"]+`","code":"unknown"`)
	pman.want("PUT", open+"/fields/"+dbtest.ID("nothing"), `{"position":1,"required":false}`, 404, "")
	for i, kind := range []string{"text", "number", "date", "select", "multi_select", "checkbox", "url", "person"} {
		pman.want("PUT", open+"/fields/"+ids[kind], fmt.Sprintf(`{"position":%d,"required":false}`, 10+i), 204, "")
	}
	pman.want("GET", open, "", 200, `{"id":"`+ids["text"]+`","name":"My text","kind":"text","options":[],"archived_at":null,"position":10,"required":false},{"id":"`+ids["number"]+`","name":"My number"`)

	long := strings.Repeat("ä", 1000)
	for kind, samples := range map[string]struct{ right, wrong [][2]string }{ // sent and stored, sent and the code
		"text":   {[][2]string{{`" Berlin "`, `"Berlin"`}, {`"` + long + `"`, `"` + long + `"`}, {`" "`, ``}}, [][2]string{{`"` + long + `ä"`, "invalid"}, {`5`, "invalid"}, {`"a\nb"`, "invalid"}, {`["a"]`, "invalid"}}},
		"number": {[][2]string{{`12.5`, `12.5`}, {`-0`, `0`}, {`999999999999999`, `999999999999999`}, {`0.000001`, `0.000001`}, {`1e3`, `1000`}}, [][2]string{{`"12"`, "invalid"}, {`1234567890123456`, "invalid"}, {`0.1234567890123456`, "invalid"}, {`1e300`, "invalid"}, {`true`, "invalid"}}},
		"date":   {[][2]string{{`"2027-03-01"`, `"2027-03-01"`}}, [][2]string{{`"2027-02-30"`, "invalid"}, {`"today"`, "invalid"}, {`"0000-01-01"`, "invalid"}, {`20270301`, "invalid"}}},
		"select": {[][2]string{{`"o2"`, `"o2"`}}, [][2]string{{`"o9"`, "unknown"}, {`"Blue"`, "unknown"}, {`["o1"]`, "invalid"}}},
		"multi_select": {[][2]string{{`["o3","o1","o1"]`, `["o1","o3"]`}, {`[]`, ``}}, [][2]string{{`["o1","o9"]`, "unknown"}, {`"o1"`, "invalid"}, {`[1]`, "unknown"},
			{`["o1"` + strings.Repeat(`,"o1"`, 20) + `]`, "invalid"}}},
		"checkbox": {[][2]string{{`true`, `true`}, {`false`, ``}}, [][2]string{{`"true"`, "invalid"}, {`1`, "invalid"}}},
		"url":      {[][2]string{{`"https://a.example/b?c=1#d"`, `"https://a.example/b?c=1#d"`}, {`"http://a.example"`, `"http://a.example"`}}, [][2]string{{`"javascript:alert(1)"`, "invalid"}, {`"a.example"`, "invalid"}, {`"https://"`, "invalid"}, {`"ftp://a.example"`, "invalid"}, {`"https://a.example/a b"`, "invalid"}, {`"https://a.example/` + strings.Repeat("a", 2000) + `"`, "invalid"}}},
		"person":   {[][2]string{{`"` + dbtest.ID("guest") + `"`, `"` + dbtest.ID("guest") + `"`}}, [][2]string{{`"` + dbtest.ID("guest2") + `"`, "no_access"}, {`"` + dbtest.ID("other") + `"`, "no_access"}, {`"Ann"`, "invalid"}}},
	} {
		for _, s := range samples.right {
			a := member.want("PATCH", task, custom(kind, s[0]), 200, "")
			var got struct{ Custom map[string]json.RawMessage }
			if err := json.Unmarshal(a.Body.Bytes(), &got); err != nil || string(got.Custom[ids[kind]]) != s[1] {
				t.Errorf("%s %.40s: %s, want %s %v", kind, s[0], got.Custom[ids[kind]], s[1], err)
			}
		}
		for _, s := range samples.wrong {
			member.want("PATCH", task, custom(kind, s[0]), 422, `"field":"custom:`+ids[kind]+`","code":"`+s[1]+`"`)
		}
		member.want("PATCH", task, custom(kind, "null"), 200, "")
	}
	if left := value[string](t, conn, "select custom::text from tasks where id = $1", dbtest.ID("topen")); left != "{}" {
		t.Errorf("emptied, and yet %s", left)
	}

	// The history has old and new values. Two people who change different fields do not disturb each other.
	member.want("PATCH", task, custom("select", `"o2"`), 200, "")
	before := version()
	member.want("PATCH", task, custom("number", `3`), 200, "")
	pman.want("PATCH", task, fmt.Sprintf(`{"base_version":%d,"changes":{"custom":{%q:"x"}}}`, before, ids["text"]), 200, `"`+ids["number"]+`":3`)
	pman.want("PATCH", task, fmt.Sprintf(`{"base_version":%d,"changes":{"custom":{%q:4}}}`, before, ids["number"]), 409, `"field":"custom:`+ids["number"]+`","code":"conflict"`)
	member.want("GET", task+"/history", "", 200, `"custom:`+ids["number"]+`":[null,3]`)

	// An option that is gone keeps its name for old tasks, and nobody can choose it any more.
	admin.want("PATCH", path+"/fields/"+ids["select"], `{"options":[{"id":"o3","name":"Green","color":"green"},{"id":"o1","name":"Dark red","color":"red"},{"name":"Pink","color":"pink"}]}`, 204, "")
	member.want("GET", path+"/fields", "", 200, `"options":[{"id":"o3","name":"Green","color":"green","archived":false},{"id":"o1","name":"Dark red","color":"red","archived":false},{"id":"o4","name":"Pink","color":"pink","archived":false},{"id":"o2","name":"Blue","color":"blue","archived":true}]`)
	member.want("PATCH", task, custom("select", `"o2"`), 200, `"`+ids["select"]+`":"o2"`) // it stays
	member.want("PATCH", task, custom("select", `"o4"`), 200, `"`+ids["select"]+`":"o4"`)
	member.want("PATCH", task, custom("select", `"o2"`), 422, `"code":"unknown"`)
	admin.want("PATCH", path+"/fields/"+ids["select"], `{"name":"Colour"}`, 204, "")
	admin.want("PATCH", path+"/fields/"+ids["select"], `{"kind":"text"}`, 422, "")
	admin.want("PATCH", path+"/fields/"+ids["select"], `{"name":"Colours"}`, 409, `"code":"taken"`)
	admin.want("PATCH", path+"/fields/"+dbtest.ID("nothing"), `{"name":"X"}`, 404, "")

	// Required is asked of new tasks and of that field, not of old tasks in which something else changes.
	pman.want("PUT", open+"/fields/"+ids["date"], `{"position":12,"required":true}`, 204, "")
	member.want("PATCH", task, fmt.Sprintf(`{"base_version":%d,"changes":{"title":"Other"}}`, version()), 200, "")
	member.want("PATCH", task, custom("date", `"2027-03-01"`), 200, "")
	member.want("PATCH", task, custom("date", `null`), 422, `"code":"required"`)
	body := func(rest string) string {
		return fmt.Sprintf(`{"project_id":%q,"title":"New"%s}`, dbtest.ID("open"), rest)
	}
	member.want("POST", path+"/tasks", body(""), 422, `"field":"custom:`+ids["date"]+`","code":"required"`)
	member.want("POST", path+"/tasks", body(`,"custom":{"`+ids["date"]+`":"2027-03-01","nonsense":1}`), 422, `"field":"custom:nonsense","code":"unknown"`)
	made := member.want("POST", path+"/tasks", body(`,"custom":{"`+ids["date"]+`":"2027-03-02","`+ids["checkbox"]+`":true}`), 200, `"`+ids["date"]+`":"2027-03-02"`)
	if data := value[string](t, conn, "select data::text from events where kind = 'task.created' order by seq desc limit 1"); !strings.Contains(data, `"`+ids["date"]+`": "2027-03-02"`) {
		t.Errorf("the event has %s, the task %s", data, made.Body)
	}

	// Taken out, a field hides its values, and brings them back. The same for an archived one.
	hidden := func(when string, is bool) {
		t.Helper()
		if a := member.want("GET", task, "", 200, ""); strings.Contains(a.Body.String(), `"`+ids["date"]+`":"2027-03-01"`) == is {
			t.Errorf("%s: %s", when, a.Body)
		}
	}
	hidden("used", false)
	pman.want("DELETE", open+"/fields/"+ids["date"], "", 204, "")
	pman.want("DELETE", open+"/fields/"+ids["date"], "", 404, "")
	hidden("taken out", true)
	pman.want("PUT", open+"/fields/"+ids["date"], `{"position":1,"required":false}`, 204, "")
	hidden("back", false)
	admin.want("PATCH", path+"/fields/"+ids["date"], `{"archived":true}`, 204, "")
	hidden("archived", true)
	member.want("PATCH", task, custom("date", `"2027-03-05"`), 422, `"code":"unknown"`)
	admin.want("PATCH", path+"/fields/"+ids["date"], `{"archived":false}`, 204, "")
	hidden("not archived", false)

	// At most 30 in a project.
	exec(`with f as (insert into custom_fields (workspace_id, name, kind) select $1, 'n' || n, 'text' from generate_series(1, 30) n returning id)
		insert into project_fields (workspace_id, project_id, field_id, position) select $1, $2, id, 100 from f limit 30 - (select count(*) from project_fields where project_id = $2)`, dbtest.One, dbtest.ID("open"))
	spare := add("One more", "text", "")
	pman.want("PUT", open+"/fields/"+spare, `{"position":1,"required":false}`, 422, `"code":"too_many"`)

	// Who may what. Guests learn only of the fields of their projects.
	for _, b := range []*browser{member, guest} {
		b.want("POST", path+"/fields", `{"name":"Mine","kind":"text"}`, 403, "")
		b.want("PATCH", path+"/fields/"+ids["text"], `{"name":"Mine"}`, 403, "")
		b.want("PUT", open+"/fields/"+ids["text"], `{"position":1,"required":true}`, 403, "")
		b.want("DELETE", open+"/fields/"+ids["text"], "", 403, "")
	}
	if a := guest.want("GET", path+"/fields", "", 200, "My text"); strings.Contains(a.Body.String(), "One more") {
		t.Errorf("a guest learns of other fields: %s", a.Body)
	}
}
