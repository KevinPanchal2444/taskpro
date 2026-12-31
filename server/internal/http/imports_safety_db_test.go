package http

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/KevinPanchal2444/taskpro/server/internal/db"
	"github.com/KevinPanchal2444/taskpro/server/internal/db/dbtest"
	"github.com/KevinPanchal2444/taskpro/server/internal/db/gen"
	"github.com/KevinPanchal2444/taskpro/server/internal/imports"
)

func (j *pretendJira) issue(key string) map[string]any {
	for _, i := range j.answers.Issues {
		if i["key"] == key {
			return i["fields"].(map[string]any)
		}
	}
	return nil
}

func (i *importing) token() {
	i.t.Helper()
	now := i.see()
	body, _ := json.Marshal(map[string]any{"options": now.Options, "mapping": now.Mapping, "token": jiraToken})
	i.ask("PATCH", "", string(body), 200)
}

// A run that was cancelled while Jira was slow must not go on inside the next one.
func TestRunsOfOneImportStayApart(t *testing.T) {
	as, conn := world(t, "http_import_apart")
	b, first, second := as("owner"), newPretendJira(t), newPretendJira(t)
	fromJira(t, b)
	for _, step := range []string{"check", "start"} {
		i := newImport(t, b, conn, "jira")
		if seen := i.connect(first.URL+"/jira", "OPS"); seen.State != "draft" {
			t.Fatalf("%+v", seen)
		}
		if step == "start" {
			i.run("check")
		}
		i.ask("POST", "/"+step, "", 204)
		old := i.job()
		gate := make(chan struct{})
		first.waiting.Store(0)
		first.gate.Store(&gate)
		done := make(chan error, 1)
		go func() { done <- b.s.Imports.Work(t.Context(), old) }()
		for first.waiting.Load() == 0 {
			time.Sleep(time.Millisecond)
		}
		i.ask("POST", "/cancel", "", 204)
		i.ask("PATCH", "", fmt.Sprintf(`{"options":{"address":%q},"mapping":{},"token":"of-the-second"}`, second.URL+"/jira"), 200)
		i.ask("POST", "/check", "", 204)
		first.gate.Store(nil)
		close(gate)
		if err := <-done; !errors.Is(err, imports.ErrOver) {
			t.Errorf("%s: the old run ended with %v", step, err)
		}
		if err := b.s.Imports.Fail(t.Context(), old, "internal"); !errors.Is(err, imports.ErrOver) {
			t.Errorf("%s: the old job could end the new run: %v", step, err)
		}
		if seen := i.see(); seen.State != "running" || seen.Options.Address != second.URL+"/jira" {
			t.Errorf("%s: %s %s", step, seen.State, seen.Options.Address)
		}
		i.work()
		if _, leaked := first.tokens.Load("Bearer of-the-second"); leaked {
			t.Errorf("%s: the first Jira got the token of the second one", step)
		}
		if n := value[int](t, conn, "select count(*) from projects where key = 'OPS'"); n != 0 {
			t.Errorf("%s: the cancelled run went on writing", step)
		}
	}
}

// What an import read, and the token for it, are only for the person who began it.
func TestImportsOfOthers(t *testing.T) {
	as, conn := world(t, "http_import_others")
	b, j := as("admin"), newPretendJira(t)
	fromJira(t, b)
	i := newImport(t, b, conn, "jira")
	i.connect(j.URL+"/jira", "OPS")
	i.run("check")
	other := importing{t, as("owner"), conn, i.id}
	fromJira(t, other.b)
	if list := other.b.send("GET", inside+dbtest.One+"/imports", ""); list.Code != 200 || strings.Contains(list.Body.String(), i.id) {
		t.Errorf("%d %s", list.Code, list.Body)
	}
	other.ask("GET", "", "", 404)
	other.ask("GET", "/problems", "", 404)
	other.ask("PATCH", "", fmt.Sprintf(`{"options":{"address":%q},"mapping":{}}`, j.URL+"/jira"), 404)
	for _, step := range []string{"check", "start", "cancel"} {
		other.ask("POST", "/"+step, "", 404)
	}
	if seen := i.run("start"); seen.State != "finished" {
		t.Errorf("%+v", seen)
	}
}

func TestJiraChangesMeanwhile(t *testing.T) {
	as, conn := world(t, "http_import_meanwhile")
	b, j := as("admin"), newPretendJira(t)
	fromJira(t, b)
	i := newImport(t, b, conn, "jira")
	j.issue("OPS-4")["attachment"] = []any{map[string]any{"id": "500", "filename": "broken.txt", "size": 5}}
	i.connect(j.URL+"/jira", "OPS", "DOC_X")
	if seen := i.run("check"); seen.State != "ready" {
		t.Fatalf("%+v", seen)
	}
	// After the list of all issues and before their contents, one becomes secret and one is deleted.
	j.whole = func() {
		j.issue("OPS-9")["security"] = map[string]any{"name": "Management"}
		j.answers.Issues = slices.DeleteFunc(j.answers.Issues, func(i map[string]any) bool { return i["key"] == "OPS-6" })
	}
	seen := i.run("start")
	j.whole = nil
	if seen.State != "finished" || seen.Result.Created != 5 || seen.Result.LeftOut != 3 {
		t.Errorf("%+v %v", seen.Result, seen.Problem)
	}
	if n := value[int](t, conn, "select count(*) from tasks where title in ('Many words', 'Below something hidden')"); n != 0 {
		t.Error("a task that somebody has hidden meanwhile came over")
	}
	problems := i.problems()
	for _, part := range []string{"restricted  left out", "not_sent  left out", "files not_now broken.txt"} {
		if !strings.Contains(problems, part) {
			t.Errorf("no word of %q in\n%s", part, problems)
		}
	}

	// Jira answers again, and what was not there comes now, although the issue has not changed.
	j.issue("OPS-4")["attachment"] = []any{map[string]any{"id": "705", "filename": "plan ä.txt", "size": 5}}
	j.answers.Files["705"] = "later"
	i.token()
	i.run("check")
	if seen = i.run("start"); seen.Result.Files != 1 || seen.Result.Created != 0 || strings.Contains(i.problems(), "not_now") {
		t.Errorf("the file does not come later: %+v\n%s", seen.Result, i.problems())
	}

	// Somebody moves a task to where the person of the import cannot see it. Nothing follows it there.
	var task struct{ ID, Version string }
	task.ID = value[string](t, conn, "select id::text from tasks where title = 'Order the seals'")
	if a := as("pman").send("POST", inside+dbtest.One+"/tasks/"+task.ID+"/transfer", `{"project_id":"`+dbtest.ID("priv")+`"}`); a.Code != 200 {
		t.Fatalf("%d %s", a.Code, a.Body)
	}
	before := value[string](t, conn, "select concat_ws(' ', (select count(*) from comments where task_id = $1), (select count(*) from files where task_id = $1), (select count(*) from task_links where $1 in (from_task_id, to_task_id)))", task.ID)
	fields := j.issue("OPS-2")
	fields["updated"] = "2025-01-01T08:00:00.000+0000"
	fields["comment"] = map[string]any{"total": 1, "comments": []any{map[string]any{"id": "900", "body": "For this one only", "created": "2025-01-01T08:00:00.000+0000"}}}
	fields["attachment"] = []any{map[string]any{"id": "701", "filename": "plan ä.txt", "size": 5}, map[string]any{"id": "704", "filename": "new.txt", "size": 5}}
	j.issue("OPS-1")["updated"] = "2025-01-01T08:00:00.000+0000"
	j.issue("OPS-1")["issuelinks"] = []any{map[string]any{"type": map[string]any{"name": "Relates"}, "outwardIssue": map[string]any{"id": "10002", "key": "OPS-2"}}}
	i.token()
	i.run("check")
	seen = i.run("start")
	after := value[string](t, conn, "select concat_ws(' ', (select count(*) from comments where task_id = $1), (select count(*) from files where task_id = $1), (select count(*) from task_links where $1 in (from_task_id, to_task_id)))", task.ID)
	if seen.State != "finished" || before != after {
		t.Errorf("%s %v: %s became %s", seen.State, seen.Problem, before, after)
	}
	if problems = i.problems(); !strings.Contains(problems, " moved_here ") || !strings.Contains(problems, "links no_such_task OPS-2") {
		t.Error(problems)
	}

	// In a project of a service desk, notes among the team look like answers to the customer.
	// It has another key there by now than its issues.
	var projects []map[string]any
	if err := json.Unmarshal(j.answers.Project, &projects); err != nil {
		t.Fatal(err)
	}
	for _, p := range projects {
		if p["key"] == "OPS" {
			p["key"], p["projectTypeKey"] = "OLD", "service_desk"
		}
	}
	j.answers.Project, _ = json.Marshal(projects)
	desk := newImport(t, b, conn, "jira")
	desk.connect(j.URL+"/jira", "OLD")
	if seen = desk.run("check"); seen.State != "ready" {
		t.Fatalf("%+v", seen)
	}
	if seen = desk.run("start"); seen.State != "finished" || seen.Result.Comments != 0 || !strings.Contains(desk.problems(), "comments service_comments") {
		t.Errorf("%+v\n%s", seen.Result, desk.problems())
	}
}

func TestTokenIsForgotten(t *testing.T) {
	as, conn := world(t, "http_import_forgotten")
	b, j := as("owner"), newPretendJira(t)
	fromJira(t, b)
	i := newImport(t, b, conn, "jira")
	i.connect(j.URL+"/jira", "OPS")
	i.ask("POST", "/check", "", 204)
	i.ask("POST", "/cancel", "", 204)
	has := func() bool {
		return value[bool](t, conn, "select credentials_sealed is not null from imports where id = $1", i.id)
	}
	if has() {
		t.Error("the token outlives a cancelled check")
	}
	forget := func() {
		t.Helper()
		if err := b.s.DB.Work(t.Context(), func(tx *db.Tx) error {
			_, err := tx.ForgetImportContents(t.Context(), time.Now())
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}
	age := func(columns string) {
		t.Helper()
		if _, err := conn.Exec(t.Context(), "update imports set "+columns); err != nil {
			t.Fatal(err)
		}
	}
	age("created_at = now() - interval '40 days', finished_at = now() - interval '40 days', beat_at = now() - interval '40 days'")
	i.token()
	if forget(); !has() {
		t.Error("a token of today went with an old import")
	}
	age("beat_at = now() - interval '31 days'")
	if forget(); has() {
		t.Error("the token is still there after 31 days")
	}

	// A run that waits for its turn is not silent, however long it takes.
	i.token()
	i.ask("POST", "/check", "", 204)
	jobs := func() int {
		return value[int](t, conn, "select count(*) from river.river_job where kind = 'run_import' and args->>'import' = $1", i.id)
	}
	wait := func(more int) {
		t.Helper()
		before := jobs()
		for range 10 {
			age("beat_at = beat_at - interval '6 minutes'")
			if err := b.s.Imports.Resume(t.Context()); err != nil {
				t.Fatal(err)
			}
		}
		if n := jobs() - before; i.see().State != "running" || n != more {
			t.Errorf("a waiting run: %s with %d more jobs", i.see().State, n)
		}
	}
	wait(0)
	age("beat_at = now()") // it has begun, and the server is killed. Then its next job waits just as patiently
	wait(1)
	i.ask("POST", "/cancel", "", 204)

	// A run that brings the server down again and again is given up, also if it always comes as far as before.
	i.token()
	i.ask("POST", "/check", "", 204)
	// If the server dies before it could write that down, the next look finds the import again.
	age("stalls = 5, beat_at = now() - interval '6 minutes' where state = 'running'")
	for range 2 {
		if err := b.s.DB.Work(t.Context(), func(tx *db.Tx) error {
			if all, err := tx.StalledImports(t.Context()); err != nil || len(all) != 1 {
				t.Errorf("%v, %v", all, err)
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	age("stalls = 0")
	age("done = 5")
	// A run that is behind another one of the same import does not take away what that one has counted.
	if err := b.s.DB.Work(t.Context(), func(tx *db.Tx) error {
		return tx.ProgressImport(t.Context(), gen.ProgressImportParams{ID: uuid.MustParse(i.id), Done: 3, Result: []byte(`{"created":3}`)})
	}); err != nil {
		t.Fatal(err)
	}
	if seen := i.see(); seen.Done != 5 || seen.Result.Created == 3 {
		t.Errorf("%+v", seen)
	}
	for range 10 {
		age("beat_at = now() - interval '6 minutes' where state = 'running'")
		if err := b.s.DB.Work(t.Context(), func(tx *db.Tx) error {
			return tx.ProgressImport(t.Context(), gen.ProgressImportParams{ID: uuid.MustParse(i.id), Done: 5, Result: []byte("{}")})
		}); err != nil {
			t.Fatal(err)
		}
		age("beat_at = now() - interval '6 minutes' where state = 'running'")
		if err := b.s.Imports.Resume(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	if seen := i.see(); seen.State != "draft" || seen.Problem == nil || *seen.Problem != "stopped_often" {
		t.Errorf("%+v", seen)
	}
}
