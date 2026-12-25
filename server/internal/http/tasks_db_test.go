package http

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/KevinPanchal2444/taskpro/server/internal/db/dbtest"
)

// shown is what the tests look at in a task.
type shown struct {
	ID, Key, Title, Description, Rank string
	Version                           int
	Parent                            *string `json:"parent_id"`
	Subtasks                          []struct{ Key string }
	Counts                            struct{ Comments, Files, Subtasks, Done int }
}

func taskOf(t *testing.T, a *httptest.ResponseRecorder) (s shown) {
	t.Helper()
	if err := json.Unmarshal(a.Body.Bytes(), &s); err != nil {
		t.Fatal(err, a.Body)
	}
	return s
}

func TestTasks(t *testing.T) {
	as, conn := world(t, "http_tasks")
	path := inside + dbtest.One + "/tasks"
	pcon, project := as("member"), dbtest.ID("open")
	body := func(fields string) string { return fmt.Sprintf(`{"project_id":%q,"title":"New"%s}`, project, fields) }
	key := value[string](t, conn, "select key from projects where id = $1", project)

	// Every wrong field has its own message, and nothing is made.
	for _, c := range []struct{ fields, part string }{
		{`,"title":" "`, `"field":"title","code":"required"`},
		{`,"title":"` + strings.Repeat("ä", 501) + `"`, `"field":"title","code":"invalid"`},
		{`,"title":null`, `"field":"title","code":"required"`},
		{`,"description":"` + strings.Repeat("ä", 100_001) + `"`, `"field":"description","code":"too_long"`},
		{`,"status_id":"` + dbtest.ID("spriv") + `"`, `"field":"status_id","code":"unknown"`}, // of a project they cannot see
		{`,"status_id":"` + dbtest.ID("slook") + `"`, `"field":"status_id","code":"unknown"`}, // and of one they can
		{`,"type_id":"` + dbtest.ID("type two") + `"`, `"field":"type_id","code":"unknown"`},
		{`,"parent_id":"` + dbtest.ID("tlook") + `"`, `"field":"parent_id","code":"unknown"`},
		{`,"parent_id":"` + dbtest.ID("tpriv") + `"`, `"field":"parent_id","code":"unknown"`},
		{`,"assignee_id":"` + dbtest.ID("guest2") + `"`, `"field":"assignee_id","code":"no_access"`}, // a guest of another project
		{`,"assignee_id":"` + dbtest.ID("gone") + `"`, `"field":"assignee_id","code":"no_access"`},
		{`,"assignee_id":"` + dbtest.ID("other") + `"`, `"field":"assignee_id","code":"no_access"`},
		{`,"start_date":"2027-03-02","due_date":"2027-03-01"`, `"field":"due_date","code":"before_start"`},
		{`,"due_date":"2027-02-30"`, `"field":"due_date"`},
		{`,"due_date":"0000-01-01"`, `"field":"due_date"`},
		{`,"priority":5`, `"field":"priority"`},
	} {
		pcon.want("POST", path, strings.Replace(body(c.fields), `"title":"New","title"`, `"title"`, 1), 422, c.part)
	}
	if n := value[int](t, conn, "select count(*) from tasks where project_id = $1", project); n != 2 {
		t.Errorf("%d tasks, want 2", n)
	}

	// The shortest and the longest one.
	short := taskOf(t, pcon.want("POST", path, body(""), 200, `"type_id":"`+dbtest.ID("type one")+`","status_id":"`+dbtest.ID("sopen")+`","parent_id":null`))
	if short.Version != 1 || short.Rank <= "W" || !strings.HasPrefix(short.Key, key+"-") {
		t.Errorf("made %+v", short)
	}
	wantEvents(t, conn, `member task.created project web {"rank": "`+short.Rank+`", "title": "New", "number": `+strings.TrimPrefix(short.Key, key+"-")+`, "type_id": "`+dbtest.ID("type one")+
		`", "due_date": null, "priority": 0, "parent_id": null, "status_id": "`+dbtest.ID("sopen")+`", "start_date": null, "assignee_id": null}`)
	long := taskOf(t, pcon.want("POST", path, body(`,"description":"**What**\nand why","status_id":"`+dbtest.ID("dopen")+`","priority":4,"assignee_id":"`+dbtest.ID("guest")+
		`","start_date":"2027-03-01","due_date":"2027-03-01","parent_id":"`+short.ID+`"`), 200, `"assignee_id":"`+dbtest.ID("guest")+`","start_date":"2027-03-01","due_date":"2027-03-01"`))
	if long.Description != "**What**\nand why" || long.Rank <= short.Rank {
		t.Errorf("made %+v", long)
	}
	if a := pcon.want("GET", path+"/"+long.ID, "", 200, `"completed_at":"2`); strings.Contains(a.Body.String(), `"completed_at":null`) {
		t.Errorf("done from the start, and yet: %s", a.Body)
	}

	// By id, by key and in a list, with what lies below.
	for _, at := range []string{"/" + short.ID, "/by-key/" + short.Key, "/by-key/" + strings.ToLower(short.Key)} {
		s := taskOf(t, pcon.want("GET", path+at, "", 200, `"subtasks":1,"subtasks_done":1`))
		if len(s.Subtasks) != 1 || s.Subtasks[0].Key != long.Key {
			t.Errorf("below %s: %+v", at, s.Subtasks)
		}
	}
	for _, wrong := range []string{"NO-1", key + "-0", key + "-999", key + "-01", key, "-", key + "-99999999999", key + "-1%20or%201=1"} {
		pcon.want("GET", path+"/by-key/"+wrong, "", 404, `"not_found"`)
	}
	if _, err := conn.Exec(t.Context(), "insert into task_aliases (workspace_id, alias, project_id, task_id) values ($1, 'OLD-7', $2, $3), ($1, 'OLD-8', $4, $5)",
		dbtest.One, project, short.ID, dbtest.ID("priv"), dbtest.ID("tpriv")); err != nil {
		t.Fatal(err)
	}
	pcon.want("GET", path+"/by-key/OLD-7", "", 200, `"key":"`+short.Key+`"`)
	pcon.want("GET", path+"/by-key/OLD-8", "", 404, `"not_found"`)
	ids := []string{long.ID, dbtest.ID("tpriv"), dbtest.ID("ttheirs"), dbtest.ID("tdele"), dbtest.ID("nothing"), dbtest.ID("topen"), short.ID}
	var list struct{ Items []shown }
	if err := json.Unmarshal(pcon.want("POST", path+"/read", `{"ids":["`+strings.Join(ids, `","`)+`"]}`, 200, "").Body.Bytes(), &list); err != nil {
		t.Fatal(err)
	}
	if len(list.Items) != 3 || list.Items[0].ID != long.ID || list.Items[1].ID != dbtest.ID("topen") || list.Items[2].ID != short.ID || list.Items[1].Counts.Comments != 1 {
		t.Errorf("read %+v", list.Items)
	}

	// An edit names only what it changes.
	one := path + "/" + long.ID
	pcon.want("PATCH", one, `{"base_version":1,"changes":{}}`, 200, `"version":1`)
	pcon.want("PATCH", one, `{"base_version":2,"changes":{"title":"Later"}}`, 422, `"field":"base_version"`)
	pcon.want("PATCH", one, `{"base_version":1,"changes":{"status_id":"`+dbtest.ID("sopen")+`","start_date":null,"assignee_id":null,"description":"","title":" Next "}}`, 200, `"completed_at":null`)
	wantEvents(t, conn, `member task.updated project web {"changes": {"title": ["New", "Next"], "status_id": ["`+dbtest.ID("dopen")+`", "`+dbtest.ID("sopen")+
		`"], "start_date": ["2027-03-01", null], "assignee_id": ["`+dbtest.ID("guest")+`", null]}, "description_changed": true}`)
	pcon.want("PATCH", one, `{"base_version":2,"changes":{"start_date":"2027-03-02"}}`, 422, `"field":"due_date","code":"before_start"`)
	pcon.want("PATCH", one, `{"base_version":2,"changes":{"status_id":"`+dbtest.ID("spriv")+`"}}`, 422, `"field":"status_id","code":"unknown"`)

	// Whoever has lost the project stays responsible until somebody changes that, and the task can be edited.
	pcon.want("PATCH", one, `{"base_version":2,"changes":{"assignee_id":"`+dbtest.ID("guest")+`"}}`, 200, "")
	if _, err := conn.Exec(t.Context(), "delete from project_members where user_id = $1 and project_id = $2", dbtest.ID("guest"), project); err != nil {
		t.Fatal(err)
	}
	pcon.want("PATCH", one, `{"base_version":3,"changes":{"priority":1}}`, 200, `"assignee_id":"`+dbtest.ID("guest")+`"`)

	// In the bin it can be read, but not edited.
	if _, err := conn.Exec(t.Context(), "update tasks set deleted_at = now() where id = $1", long.ID); err != nil {
		t.Fatal(err)
	}
	pcon.want("GET", one, "", 200, `"deleted_at":"2`)
	pcon.want("PATCH", one, `{"base_version":5,"changes":{"priority":2}}`, 404, `"not_found"`)
	pcon.want("POST", path, body(`,"parent_id":"`+long.ID+`"`), 422, `"field":"parent_id","code":"unknown"`)
}

func TestTwoPeopleEditATask(t *testing.T) {
	as, conn := world(t, "http_merges")
	path := inside + dbtest.One + "/tasks"
	text, err := os.ReadFile("../../../testdata/merges.json")
	if err != nil {
		t.Fatal(err)
	}
	var samples []struct {
		Name                string
		First, Then, Second map[string]any
		Conflict            []string
	}
	if err := json.Unmarshal(text, &samples); err != nil || len(samples) < 12 {
		t.Fatal(len(samples), err)
	}
	they, me := as("pman"), as("member")
	for _, s := range samples {
		made := taskOf(t, they.want("POST", path, fmt.Sprintf(`{"project_id":%q,"title":"Before","description":"Before","due_date":"2027-03-01"}`, dbtest.ID("open")), 200, ""))
		version := made.Version
		edit := func(who *browser, base int, changes map[string]any, status int) *httptest.ResponseRecorder {
			body, err := json.Marshal(map[string]any{"base_version": base, "changes": changes})
			if err != nil {
				t.Fatal(err)
			}
			return who.want("PATCH", path+"/"+made.ID, string(body), status, "")
		}
		for _, changes := range []map[string]any{s.First, s.Then} {
			if changes != nil {
				version = taskOf(t, edit(they, version, changes, 200)).Version
			}
		}
		status := 200
		if len(s.Conflict) > 0 {
			status = 409
		}
		a := edit(me, made.Version, s.Second, status)
		now := map[string]any{}
		var answer struct {
			Code    string
			Errors  []FieldFault
			Current map[string]any
		}
		if err := json.Unmarshal(a.Body.Bytes(), &answer); err != nil {
			t.Fatal(err)
		}
		var fields []string
		for _, e := range answer.Errors {
			fields = append(fields, e.Field)
		}
		if !slices.Equal(fields, s.Conflict) && len(fields)+len(s.Conflict) > 0 {
			t.Errorf("%s: a conflict about %q, want %q", s.Name, fields, s.Conflict)
		}
		if err := json.Unmarshal(they.want("GET", path+"/"+made.ID, "", 200, "").Body.Bytes(), &now); err != nil {
			t.Fatal(err)
		}
		// After a conflict everything is theirs, and the answer shows it. Otherwise both edits are there.
		want := map[string]any{}
		for _, changes := range []map[string]any{s.First, s.Then, s.Second} {
			for name, v := range changes {
				want[name] = v
			}
		}
		if len(s.Conflict) > 0 {
			for name := range s.Second {
				delete(want, name)
			}
			for _, changes := range []map[string]any{s.First, s.Then} {
				for name, v := range changes {
					want[name] = v
				}
			}
			for _, field := range s.Conflict {
				if answer.Code != "conflict" || answer.Current[field] != now[field] {
					t.Errorf("%s: %s, and %s is %v", s.Name, a.Body, field, now[field])
				}
			}
		}
		for name, v := range want {
			if now[name] != v {
				t.Errorf("%s: %s is %v, want %v", s.Name, name, now[name], v)
			}
		}
	}

	// When a status is deleted, its tasks get another one. Whoever still has the old one before them must hear of it.
	made := taskOf(t, they.want("POST", path, fmt.Sprintf(`{"project_id":%q,"title":"Moved"}`, dbtest.ID("open")), 200, ""))
	they.want("POST", inside+dbtest.One+"/projects/"+dbtest.ID("open")+"/statuses", `{"name":"Review","category":"todo","color":"red"}`, 200, "")
	review := value[string](t, conn, "select id::text from statuses where name = 'Review'")
	they.want("DELETE", inside+dbtest.One+"/statuses/"+dbtest.ID("sopen")+"?move_to="+review, "", 204, "")
	me.want("PATCH", path+"/"+made.ID, `{"base_version":1,"changes":{"status_id":"`+dbtest.ID("dopen")+`"}}`, 409, `"field":"status_id","code":"conflict"`)
	me.want("PATCH", path+"/"+made.ID, `{"base_version":1,"changes":{"title":"Mine"}}`, 200, `"title":"Mine"`)
}

func TestSubtasks(t *testing.T) {
	as, conn := world(t, "http_subtasks")
	path, pman := inside+dbtest.One+"/tasks", as("pman")
	add := func(parent string, status int, part string) string {
		t.Helper()
		body := fmt.Sprintf(`{"project_id":%q,"title":"T"`, dbtest.ID("open"))
		if parent != "" {
			body += fmt.Sprintf(`,"parent_id":%q`, parent)
		}
		return taskOf(t, pman.want("POST", path, body+"}", status, part)).ID
	}
	below := func(task, parent string, status int, part string) {
		t.Helper()
		s := taskOf(t, pman.want("GET", path+"/"+task, "", 200, ""))
		pman.want("PATCH", path+"/"+task, fmt.Sprintf(`{"base_version":%d,"changes":{"parent_id":%s}}`, s.Version, parent), status, part)
	}
	quoted := func(id string) string { return `"` + id + `"` }
	a := add("", 200, "")
	b := add(a, 200, "")
	c := add(b, 200, "")
	d := add(c, 200, "")
	add(d, 422, `"field":"parent_id","code":"too_deep"`)
	x := add("", 200, "")
	y := add(x, 200, "")
	below(x, quoted(c), 422, `"code":"too_deep"`) // y would be the fifth
	below(x, quoted(b), 200, "")                  // and now it is the fourth
	below(a, quoted(a), 422, `"code":"loop"`)
	below(a, quoted(y), 422, `"code":"loop"`)
	below(b, "null", 200, `"parent_id":null`)
	below(a, quoted(y), 200, "") // a has nothing below it any more
	below(x, quoted(a), 422, `"code":"loop"`)

	// Two people put two tasks below each other at the same moment. The second one waits, and then sees the loop.
	one, two := add("", 200, ""), add("", 200, "")
	tx, err := conn.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(t.Context(), "select pg_advisory_xact_lock(hashtextextended($1, 0))", dbtest.ID("open")); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(t.Context(), "update tasks set parent_id = $1 where id = $2", one, two); err != nil {
		t.Fatal(err)
	}
	answer := make(chan *httptest.ResponseRecorder)
	go func() {
		answer <- pman.send("PATCH", path+"/"+one, fmt.Sprintf(`{"base_version":1,"changes":{"parent_id":%q}}`, two))
	}()
	select {
	case a := <-answer:
		t.Fatalf("did not wait: %d %s", a.Code, a.Body)
	case <-time.After(500 * time.Millisecond):
	}
	if err := tx.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	if a := <-answer; a.Code != 422 || !strings.Contains(a.Body.String(), `"code":"loop"`) {
		t.Errorf("%d %s, want a loop", a.Code, a.Body)
	}
}

func TestTasksAtTheSameMoment(t *testing.T) {
	as, conn := world(t, "http_tasks_at_once")
	path := inside + dbtest.One + "/tasks"
	pman, body := as("pman"), fmt.Sprintf(`{"project_id":%q,"title":"At once"}`, dbtest.ID("open"))
	keyed := func(who *browser, key, path, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("POST", path, strings.NewReader(body))
		r.RemoteAddr = who.ip + ":1234"
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Idempotency-Key", key)
		r.Header.Set("Cookie", cookieName+"="+who.cookie)
		return send(who.s, r)
	}
	atOnce := func(n int, do func(i int) *httptest.ResponseRecorder) []shown {
		t.Helper()
		answers := make([]*httptest.ResponseRecorder, n)
		var all sync.WaitGroup
		for i := range n {
			all.Go(func() {
				answers[i] = do(i)
			})
		}
		all.Wait()
		tasks := make([]shown, n)
		for i, a := range answers {
			if a.Code != 200 {
				t.Fatalf("%d %s", a.Code, a.Body)
			}
			tasks[i] = taskOf(t, a)
		}
		return tasks
	}
	var people []*browser // more than one, because nobody may do ten things at once
	for _, who := range []string{"owner", "owner2", "admin", "admin2", "member", "member2", "pman", "guest"} {
		people = append(people, as(who))
	}
	keys, ranks := map[string]bool{}, map[string]bool{}
	for _, s := range atOnce(50, func(i int) *httptest.ResponseRecorder { return people[i%len(people)].send("POST", path, body) }) {
		keys[s.Key], ranks[s.Rank] = true, true
	}
	if len(keys) != 50 || len(ranks) != 50 {
		t.Errorf("50 tasks have %d keys and %d places", len(keys), len(ranks))
	}

	count := func() int { return value[int](t, conn, "select count(*) from tasks") }
	before := count()
	for _, s := range atOnce(5, func(int) *httptest.ResponseRecorder { return keyed(pman, "0198f3c1-one", path, body) }) {
		if s.ID == "" || value[int](t, conn, "select count(*) from tasks where id = $1 and title = $2", s.ID, s.Title) != 1 {
			t.Errorf("the answer is %+v", s)
		}
	}
	if n := count() - before; n != 1 {
		t.Errorf("the same request five times made %d tasks", n)
	}
	first := keyed(pman, "0198f3c1-one", path, body).Body.String()
	if again := keyed(pman, "0198f3c1-one", path, body).Body.String(); again != first || !strings.Contains(first, `"label_ids":[]`) {
		t.Errorf("another answer:\n%s\n%s", again, first)
	}
	for _, c := range []struct {
		who             *browser
		key, path, body string
		status          int
		part            string
	}{
		{pman, "0198f3c1-one", path, strings.Replace(body, "At once", "Another", 1), 422, `"idempotency_mismatch"`},
		{pman, "0198f3c1-one", inside + dbtest.One + "/projects", `{"key":"NEW","name":"New"}`, 422, `"idempotency_mismatch"`},
		{as("member"), "0198f3c1-one", path, body, 200, `"key"`}, // the keys of another person
		{pman, "short", path, body, 422, `"field":"Idempotency-Key"`},
		{pman, strings.Repeat("a", 101), path, body, 422, `"field":"Idempotency-Key"`},
		{pman, "with a space", path, body, 422, `"field":"Idempotency-Key"`},
		{pman, "a-refused-one", path, `{"project_id":"` + dbtest.ID("open") + `"}`, 422, `"field":"title"`}, // is not remembered
		{pman, "a-refused-one", path, body, 200, `"key"`},
		{pman, "a-new-project", inside + dbtest.One + "/projects", `{"key":"NEW","name":"New"}`, 200, `"key":"NEW"`},
		{pman, "a-new-project", inside + dbtest.One + "/projects", `{"key":"NEW","name":"New"}`, 200, `"key":"NEW"`},
	} {
		if a := keyed(c.who, c.key, c.path, c.body); a.Code != c.status || !strings.Contains(a.Body.String(), c.part) {
			t.Errorf("%s %s: %d %s, want %d %s", c.key, c.body, a.Code, a.Body, c.status, c.part)
		}
	}
	if n := count() - before; n != 3 {
		t.Errorf("%d tasks in the end, want 3", n)
	}
}
