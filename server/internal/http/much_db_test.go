package http

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/KevinPanchal2444/taskpro/server/internal/db/dbtest"
)

func exec(t *testing.T, conn *pgx.Conn, sql string, args ...any) {
	t.Helper()
	if _, err := conn.Exec(t.Context(), sql, args...); err != nil {
		t.Fatal(err)
	}
}

const subtasks = `insert into tasks (workspace_id, project_id, number, type_id, status_id, title, rank, created_by, parent_id)
	select workspace_id, project_id, 1000 + n, type_id, status_id, 'T' || n, 'X' || lpad(((n * 7919) % 20011)::text, 6, '0') || '1', created_by, id from tasks, generate_series(1, $2::int) n where id = $1`

// The guards of the database ask once for each statement and not for each task, for which every project costs a little.
func TestManySubtasksInManyProjects(t *testing.T) {
	as, conn := world(t, "http_much")
	exec(t, conn, `insert into projects (workspace_id, key, name, created_by) select $1, 'Z' || n, 'Z', $2 from generate_series(1, 300) n`, dbtest.One, dbtest.ID("owner"))
	exec(t, conn, subtasks, dbtest.ID("topen"), 3000)
	path := inside + dbtest.One + "/tasks/" + dbtest.ID("topen")
	as("member").want("DELETE", path, "", 200, "")
	as("member").want("POST", path+"/restore", "", 200, "")
	if n := value[int](t, conn, "select count(*) from tasks where parent_id = $1 and deleted_at is null", dbtest.ID("topen")); n < 3000 {
		t.Errorf("only %d came back", n)
	}
}

// Both write the same tasks, in another order. Then one of them must wait until the other is ready.
func TestBinBesideStatuses(t *testing.T) {
	as, conn := world(t, "http_beside")
	exec(t, conn, subtasks, dbtest.ID("topen"), 4000)
	exec(t, conn, "analyze tasks")
	in := inside + dbtest.One
	var all sync.WaitGroup
	send := func(who *browser, method, path, body string) {
		// On a busy computer one of them may wait too long. What counts is that they do not wait for each other.
		if a := who.send(method, path, body); a.Code >= 300 && a.Code != 503 {
			t.Errorf("%s %s: %d %s", method, path, a.Code, a.Body)
		}
	}
	all.Go(func() {
		for range 6 {
			send(as("member"), "DELETE", in+"/tasks/"+dbtest.ID("topen"), "")
			send(as("member"), "POST", in+"/tasks/"+dbtest.ID("topen")+"/restore", "")
		}
	})
	all.Go(func() {
		for n := range 12 {
			send(as("pman"), "PATCH", in+"/statuses/"+dbtest.ID("sopen"), fmt.Sprintf(`{"category":%q}`, []string{"done", "todo"}[n%2]))
		}
	})
	all.Wait()
	if n := value[int](t, conn, "select deadlocks from pg_stat_database where datname = current_database()"); n > 0 {
		t.Errorf("%d times two waited for each other", n)
	}
}

// 200 of the longest comments would be 40 MB in one answer.
func TestPagesOfLongComments(t *testing.T) {
	as, conn := world(t, "http_long")
	exec(t, conn, "insert into comments (workspace_id, project_id, task_id, author_id, body) select workspace_id, project_id, id, $2, repeat('😀', 50000) from tasks, generate_series(1, 25) where id = $1", dbtest.ID("topen"), dbtest.ID("member"))
	want := value[int](t, conn, "select count(*) from comments where task_id = $1", dbtest.ID("topen"))
	seen := map[string]bool{}
	for cursor, pages := "", 1; ; pages++ {
		a := as("pview").want("GET", inside+dbtest.One+"/tasks/"+dbtest.ID("topen")+"/comments?limit=200"+cursor, "", 200, "")
		if a.Body.Len() > 2_500_000 {
			t.Errorf("a page has %d bytes", a.Body.Len())
		}
		var page struct {
			Items []struct{ ID string }
			Next  *string `json:"next_cursor"`
		}
		if err := json.Unmarshal(a.Body.Bytes(), &page); err != nil {
			t.Fatal(err)
		}
		for _, c := range page.Items {
			seen[c.ID] = true
		}
		if page.Next == nil || pages > 10 {
			break
		}
		cursor = "&cursor=" + *page.Next
	}
	if len(seen) != want {
		t.Errorf("%d of %d comments on all pages together", len(seen), want)
	}
}

// slowReader takes nothing of the answer until it is let go.
type slowReader struct {
	*httptest.ResponseRecorder
	arrived chan<- struct{}
	letGo   <-chan struct{}
}

func (w slowReader) Write(b []byte) (int, error) {
	w.arrived <- struct{}{}
	<-w.letGo
	return len(b), nil
}

// A finished answer takes no place any more, but it waits in memory for whoever reads slowly.
func TestUnreadAnswers(t *testing.T) {
	as, conn := world(t, "http_unread")
	exec(t, conn, "insert into comments (workspace_id, project_id, task_id, author_id, body) select workspace_id, project_id, id, $2, repeat('😀', 50000) from tasks, generate_series(1, 12) where id = $1", dbtest.ID("topen"), dbtest.ID("member"))
	path := inside + dbtest.One + "/tasks/" + dbtest.ID("topen") + "/comments?limit=200"
	b := as("pview")
	arrived, letGo := make(chan struct{}), make(chan struct{})
	var all sync.WaitGroup
	waiting := 0
	for ; waiting < 20 && (waiting == 0 || b.send("GET", path, "").Code == 200); waiting++ {
		r := httptest.NewRequest("GET", path, nil)
		r.RemoteAddr = "192.0.2.7:1234"
		r.Header.Set("Cookie", cookieName+"=pview")
		all.Go(func() { b.s.ServeHTTP(slowReader{httptest.NewRecorder(), arrived, letGo}, r) })
		<-arrived
	}
	if waiting > 10 {
		t.Errorf("%d answers of 2 MB wait for one person", waiting)
	}
	as("member").want("GET", path, "", 200, "") // nobody else notices
	close(letGo)
	all.Wait()
	b.want("GET", path, "", 200, "")
}

func TestManyWords(t *testing.T) {
	as, _ := world(t, "http_words")
	find := func(conditions ...string) *httptest.ResponseRecorder {
		var filter []string
		for _, words := range conditions {
			filter = append(filter, fmt.Sprintf(`{"field":"text","op":"contains","values":[%q]}`, words))
		}
		return as("guest").send("POST", inside+dbtest.One+"/tasks/query", `{"sort":[{"field":"updated_at","direction":"desc"}],"filter":[`+strings.Join(filter, ",")+`]}`)
	}
	if a := find("a b c d e f g h i j", "k l m n o p q r s t", strings.Repeat("A b ", 50)); a.Code != 200 {
		t.Errorf("20 words, some of them again: %d %s", a.Code, a.Body)
	}
	if a := find("a b c d e f g h i j", "k l m n o p q r s t", "u"); a.Code != 422 || !strings.Contains(a.Body.String(), "filter[2].values") {
		t.Errorf("21 words: %d %s", a.Code, a.Body)
	}
}

// The answer to a conflict shows the task as it is, without the labels of the edit that was refused.
func TestConflictWithLabels(t *testing.T) {
	as, _ := world(t, "http_conflict")
	in := inside + dbtest.One + "/tasks"
	made := taskOf(t, as("member").want("POST", in, fmt.Sprintf(`{"project_id":%q,"title":"T"}`, dbtest.ID("open")), 200, ""))
	as("pman").want("PATCH", in+"/"+made.ID, `{"base_version":1,"changes":{"title":"Theirs"}}`, 200, "")
	a := as("member").want("PATCH", in+"/"+made.ID, fmt.Sprintf(`{"base_version":1,"changes":{"title":"Mine","labels_add":[%q]}}`, dbtest.ID("unused one")), 409, "")
	if !strings.Contains(a.Body.String(), `"label_ids":[]`) {
		t.Errorf("a label that was not saved: %s", a.Body)
	}
}

func TestZeroIDs(t *testing.T) {
	as, _ := world(t, "http_zero")
	for _, field := range []string{"status_id", "type_id", "parent_id", "assignee_id"} {
		a := as("member").send("POST", inside+dbtest.One+"/tasks", fmt.Sprintf(`{"project_id":%q,"title":"T",%q:"00000000-0000-0000-0000-000000000000"}`, dbtest.ID("open"), field))
		if a.Code != 422 || !strings.Contains(a.Body.String(), field) {
			t.Errorf("%s: %d %s", field, a.Code, a.Body)
		}
	}
}

// Nothing stays of a task that is gone for good, and whoever has left gets no answer from before again.
func TestStoredTask(t *testing.T) {
	as, conn := world(t, "http_stored")
	in, body := inside+dbtest.One+"/tasks", fmt.Sprintf(`{"project_id":%q,"title":"By mistake","description":"a password by mistake"}`, dbtest.ID("open"))
	first := keyed(as("member"), "stored-key-1", in, body)
	if again := keyed(as("member"), "stored-key-1", in, body); again.Code != 200 || again.Body.String() != first.Body.String() {
		t.Fatalf("sent again: %d %s", again.Code, again.Body)
	}
	exec(t, conn, "delete from tasks where id = $1", taskOf(t, first).ID)
	if n := value[int](t, conn, "select count(*) from idempotency_keys where response_body::text ilike '%by mistake%'"); n != 0 {
		t.Errorf("%d stored answers still have the text", n)
	}
	exec(t, conn, "update workspace_members set removed_at = now() where workspace_id = $1 and user_id = $2", dbtest.One, dbtest.ID("member"))
	if a := keyed(as("member"), "stored-key-1", in, body); a.Code != 404 {
		t.Errorf("somebody who has left gets %d %s", a.Code, a.Body)
	}
}

// The same for a project: whoever has been taken out of it does not get it from the stored answer.
func TestStoredProject(t *testing.T) {
	as, conn := world(t, "http_stored_project")
	in, body := inside+dbtest.One+"/projects", `{"key":"SECR","name":"Secret","visibility":"private"}`
	first := keyed(as("member"), "stored-key-2", in, body)
	if again := keyed(as("member"), "stored-key-2", in, body); again.Code != 200 || again.Body.String() != first.Body.String() {
		t.Fatalf("sent again: %d %s", again.Code, again.Body)
	}
	project := taskOf(t, first).ID
	exec(t, conn, "insert into project_members (workspace_id, project_id, user_id, role) values ($1, $2, $3, 'manager')", dbtest.One, project, dbtest.ID("pman"))
	exec(t, conn, "delete from project_members where project_id = $1 and user_id = $2", project, dbtest.ID("member"))
	if a := keyed(as("member"), "stored-key-2", in, body); a.Code != 404 {
		t.Errorf("whoever has lost the project gets %d %s", a.Code, a.Body)
	}
}

// For each task its stored answer is looked for, among those of a day.
func TestPurgingBesideManyStoredAnswers(t *testing.T) {
	_, conn := world(t, "http_stored_many")
	exec(t, conn, subtasks, dbtest.ID("topen"), 1000)
	exec(t, conn, `insert into idempotency_keys (user_id, key, request_hash, response_status, response_body)
		select created_by, 'stored-key-' || n, '\x00', 200, jsonb_build_object('Body', jsonb_build_object('id', gen_random_uuid(), 'title', 'T')) from tasks, generate_series(1, 10000) n where id = $1`, dbtest.ID("topen"))
	start := time.Now()
	exec(t, conn, "delete from tasks where parent_id = $1", dbtest.ID("topen"))
	if took := time.Since(start); took > 3*time.Second {
		t.Errorf("1,000 tasks took %s", took)
	}
}
