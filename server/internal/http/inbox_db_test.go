package http

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/KevinPanchal2444/taskpro/server/internal/db/dbtest"
)

func TestWatching(t *testing.T) {
	as, conn := world(t, "http_watching")
	exec(t, conn, "delete from task_watchers")
	path := inside + dbtest.One + "/tasks/" + dbtest.ID("topen")
	watch := func(who, person string, status int, part string) {
		t.Helper()
		as(who).want("PUT", path+"/watchers/"+dbtest.ID(person), "", status, part)
	}
	watched := func(want ...string) {
		t.Helper()
		var task struct {
			WatcherIDs []string `json:"watcher_ids"`
		}
		if err := json.Unmarshal(as("owner").want("GET", path, "", 200, "").Body.Bytes(), &task); err != nil {
			t.Fatal(err)
		}
		for i, who := range want {
			want[i] = dbtest.ID(who)
		}
		slices.Sort(want)
		if !slices.Equal(task.WatcherIDs, want) {
			t.Errorf("watched by %v, want %v", task.WatcherIDs, want)
		}
	}
	watched()
	watch("member", "member", 204, "")
	watch("member", "guest", 204, "")
	watch("guest2", "guest2", 404, "not_found")
	watch("member", "guest2", 422, "no_access")
	watch("member", "other", 422, "no_access")
	watched("member", "guest")
	as("guest").want("DELETE", path+"/watchers/me", "", 204, "")
	watched("member")
	watch("member", "guest", 204, "") // the guest has decided otherwise
	watched("member")
	watch("guest", "guest", 204, "")
	watched("member", "guest")
	as("member").want("PATCH", path, `{"base_version":1,"changes":{"assignee_id":"`+dbtest.ID("member2")+`"}}`, 200, "")
	as("pman").want("POST", path+"/comments", `{"body":"Text"}`, 200, "")
	watched("member", "guest", "member2", "pman")
	exec(t, conn, "update workspace_members set removed_at = now() where user_id = $1", dbtest.ID("member2"))
	watched("member", "guest", "pman")
	as("member").want("PUT", inside+dbtest.One+"/tasks/"+dbtest.ID("tpriv")+"/watchers/"+dbtest.ID("member"), "", 404, "not_found")
	// Reading is enough to watch, but not to choose others.
	look := inside + dbtest.One + "/tasks/" + dbtest.ID("tlook") + "/watchers/"
	as("member").want("PUT", look+dbtest.ID("member"), "", 204, "")
	as("member").want("PUT", look+dbtest.ID("guest"), "", 403, "forbidden")
}

func TestInbox(t *testing.T) {
	as, conn := world(t, "http_inbox")
	in := inside + dbtest.One + "/notifications"
	exec(t, conn, "delete from notifications")
	exec(t, conn, `insert into comments (id, workspace_id, project_id, task_id, author_id, body) values (t.id('said'), t.id('one'), t.id('open'), t.id('topen'), t.id('member2'), $1)`,
		"Look, [@](user:"+dbtest.ID("member")+")! "+strings.Repeat("ä", 400))
	exec(t, conn, "insert into events (workspace_id, seq, kind, audience, project_id, task_id, actor_id, via, subject_id) values (t.id('one'), 101, 'comment.created', 'project', t.id('open'), t.id('topen'), t.id('member2'), 'web', t.id('said'))")
	exec(t, conn, "update workspace_counters set last_seq = 101 where workspace_id = t.id('one')")
	add := func(name, who, kind, project, task string, seq int) {
		t.Helper()
		exec(t, conn, "insert into notifications (id, workspace_id, user_id, kind, project_id, task_id, actor_id, event_seq, dedupe_key) values (uuidv7(), t.id('one'), t.id($1), $2, t.id($3), (select id from tasks where id = t.id($4)), t.id('member2'), $5, $6)",
			who, kind, project, task, seq, name)
	}
	add("a", "member", "assigned", "open", "topen", 1)
	add("b", "member", "mentioned", "open", "topen", 101)
	add("c", "member", "commented", "open", "uopen", 2)
	add("d", "member", "added_to_project", "look", "none", 3)
	add("e", "guest", "assigned", "open", "topen", 1)
	add("f", "member", "commented", "priv", "tpriv", 4) // the project was lost since

	type entry struct {
		ID, Kind, Quote string
		ReadAt          *string `json:"read_at"`
		CommentID       *string `json:"comment_id"`
		Task            *struct{ Key, Title string }
	}
	type list struct {
		Items      []entry
		NextCursor string `json:"next_cursor"`
	}
	look := func(query string) (l list) {
		t.Helper()
		if err := json.Unmarshal(as("member").want("GET", in+query, "", 200, "").Body.Bytes(), &l); err != nil {
			t.Fatal(err)
		}
		return l
	}
	kinds := func(l list) (s string) {
		for _, e := range l.Items {
			s += e.Kind + " "
		}
		return strings.TrimSpace(s)
	}
	unread := func(n int) {
		t.Helper()
		as("member").want("GET", in+"/count", "", 200, fmt.Sprintf(`"unread":%d,`, n))
	}
	all := look("")
	if got := kinds(all); got != "added_to_project commented mentioned assigned" {
		t.Error("the inbox shows", got)
	}
	if e := all.Items[2]; e.Quote != "Look, @! "+strings.Repeat("ä", 291) || e.CommentID == nil || *e.CommentID != dbtest.ID("said") || e.Task == nil || e.Task.Title != "secret plan open" {
		t.Errorf("a mention looks like %+v", e)
	}
	if all.Items[0].Task != nil || all.Items[1].Quote != "" {
		t.Errorf("%+v", all.Items[:2])
	}
	first := look("?limit=3")
	if rest := look("?limit=3&cursor=" + first.NextCursor); kinds(first) != "added_to_project commented mentioned" || kinds(rest) != "assigned" {
		t.Errorf("pages: %s, then %s", kinds(first), kinds(rest))
	}
	unread(4)

	mark := func(body, part string) string {
		t.Helper()
		var out struct{ At string }
		if err := json.Unmarshal(as("member").want("POST", in+"/read", body, 200, part).Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		return out.At
	}
	mark(`{"ids":["`+all.Items[0].ID+`"]}`, `"at":"`)
	unread(3)
	mark(`{"task_id":"`+dbtest.ID("topen")+`"}`, `"at":"`)
	unread(1)
	at := mark(`{"all":true}`, `"at":"`)
	unread(0)
	mark(`{"all":true}`, `"at":null`)
	if got := kinds(look("?unread=true")); got != "" {
		t.Error("still unread:", got)
	}
	mark(`{"undo":"`+at+`"}`, "")
	if got := kinds(look("?unread=true")); got != "commented" {
		t.Error("after taking it back these are unread:", got)
	}
	as("member").want("POST", in+"/read", `{}`, 422, "Send one of")
	as("member").want("POST", in+"/read", `{"all":true,"task_id":"`+dbtest.ID("topen")+`"}`, 422, "Send one of")

	// Somebody else's stays as it is, also with its id.
	as("member").want("POST", in+"/read", `{"ids":["`+value[string](t, conn, "select id::text from notifications where dedupe_key = 'e'")+`"]}`, 200, `"at":null`)
	as("guest").want("GET", in+"/count", "", 200, `"unread":1,`)
	exec(t, conn, "update tasks set deleted_at = now() where id = $1", dbtest.ID("topen"))
	if got := kinds(look("")); got != "added_to_project commented" {
		t.Error("with a task in the bin the inbox shows", got)
	}
	as("guest").want("GET", in+"/count", "", 200, `"unread":0,`)
	if got := events(t, conn, 1); !strings.HasPrefix(got, `member notification.read person member web {"ids": [`) {
		t.Error("the other devices hear", got)
	}
}
