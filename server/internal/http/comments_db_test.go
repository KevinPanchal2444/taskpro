package http

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/KevinPanchal2444/taskpro/server/internal/db/dbtest"
)

type said struct {
	ID, Body string
	Edited   *string `json:"edited_at"`
}

func TestComments(t *testing.T) {
	as, conn := world(t, "http_comments")
	task, space := inside+dbtest.One+"/tasks/"+dbtest.ID("tpriv"), inside+dbtest.One+"/comments/"
	pcom, pman := as("pcom"), as("pman")
	add := func(b *browser, body string) (s said) {
		t.Helper()
		if err := json.Unmarshal(b.want("POST", task+"/comments", fmt.Sprintf(`{"body":%q}`, body), 200, "").Body.Bytes(), &s); err != nil {
			t.Fatal(err)
		}
		return s
	}
	if _, err := conn.Exec(t.Context(), "delete from comments where task_id = $1", dbtest.ID("tpriv")); err != nil {
		t.Fatal(err)
	}

	for _, c := range []struct{ body, part string }{{"", `"code":"required"`}, {`\n `, `"code":"required"`}, {strings.Repeat("ä", 50_001), `"code":"too_long"`}} {
		pcom.want("POST", task+"/comments", `{"body":"`+c.body+`"}`, 422, `"field":"body",`+c.part)
	}
	first := add(pcom, "**First**\n")
	wantEvents(t, conn, "pcom comment.created project web")
	if first.Body != "**First**\n" || first.Edited != nil {
		t.Errorf("%+v", first)
	}
	if long := strings.Repeat("ä", 50_000); add(pman, long).Body != long {
		t.Error("the longest comment has another text")
	}
	third := add(pcom, "Third")

	// Oldest first, in pages.
	pcom.want("GET", task, "", 200, `"comments":3`)
	var page struct {
		Items []said
		Next  *string `json:"next_cursor"`
	}
	var bodies []string
	for query := "?limit=2"; query != ""; {
		page.Next = nil
		if err := json.Unmarshal(as("pview").want("GET", task+"/comments"+query, "", 200, "").Body.Bytes(), &page); err != nil {
			t.Fatal(err)
		}
		for _, s := range page.Items {
			bodies = append(bodies, s.Body[:min(5, len(s.Body))])
		}
		if query = ""; page.Next != nil {
			query = "?limit=2&cursor=" + *page.Next
		}
	}
	if got := strings.Join(bodies, ","); got != "**Fir,ä"+"ä\xc3,Third" {
		t.Errorf("%q", got)
	}
	pcom.want("GET", task+"/comments?cursor=x", "", 422, `"field":"cursor"`)

	// Only the author changes a comment, and it says so. The same text again is no change.
	pman.want("PATCH", space+first.ID, `{"body":"Not mine"}`, 403, `"forbidden"`)
	pcom.want("PATCH", space+first.ID, `{"body":" "}`, 422, `"field":"body"`)
	pcom.want("PATCH", space+first.ID, `{"body":"**First**\n"}`, 200, `"edited_at":null`)
	if got := value[int](t, conn, "select count(*) from events where kind = 'comment.updated'"); got != 0 {
		t.Errorf("%d events for nothing", got)
	}
	if a := pcom.want("PATCH", space+first.ID, `{"body":"Changed"}`, 200, `"body":"Changed"`); strings.Contains(a.Body.String(), `"edited_at":null`) {
		t.Errorf("no mark that it was changed: %s", a.Body)
	}
	wantEvents(t, conn, "pcom comment.updated project web")

	// Authors delete their own, managers all. Whoever comments cannot delete those of others.
	pcom.want("DELETE", space+page.Items[0].ID, "", 204, "") // Third
	mans := value[string](t, conn, "select id from comments where author_id = $1", dbtest.ID("pman"))
	pcom.want("DELETE", space+mans, "", 403, `"forbidden"`)
	pman.want("DELETE", space+first.ID, "", 204, "")
	wantEvents(t, conn, "pcom comment.deleted project web", "pman comment.deleted project web")
	pman.want("DELETE", space+third.ID, "", 404, `"not_found"`)

	// Below a task in the bin nothing is added, changed or deleted.
	if _, err := conn.Exec(t.Context(), "update tasks set deleted_at = now() where id = $1", dbtest.ID("tpriv")); err != nil {
		t.Fatal(err)
	}
	pman.want("POST", task+"/comments", `{"body":"Late"}`, 404, `"not_found"`)
	pman.want("PATCH", space+mans, `{"body":"Late"}`, 404, `"not_found"`)
	pman.want("DELETE", space+mans, "", 404, `"not_found"`)
	pman.want("GET", task+"/comments", "", 200, mans)
}

// After a comment is changed or deleted, its old text stands nowhere any more, also not in the answer that is kept for a
// request that is sent again.
func TestNoTraceOfAComment(t *testing.T) {
	as, conn := world(t, "http_trace")
	task, space := inside+dbtest.One+"/tasks/"+dbtest.ID("tpriv")+"/comments", inside+dbtest.One+"/comments/"
	places := func() int {
		t.Helper()
		rows, _ := conn.Query(t.Context(), `select format('select %L, count(*) from %I.%I x where x::text ilike ''%%aardvark%%''', c.relname, n.nspname, c.relname)
			from pg_class c join pg_namespace n on n.oid = c.relnamespace where c.relkind = 'r' and n.nspname in ('public', 'auth')`)
		var queries []string
		for rows.Next() {
			var q string
			if err := rows.Scan(&q); err != nil {
				t.Fatal(err)
			}
			queries = append(queries, q)
		}
		if rows.Err() != nil || len(queries) < 30 {
			t.Fatal(len(queries), rows.Err())
		}
		found := 0
		for _, q := range queries {
			var name string
			var n int
			if err := conn.QueryRow(t.Context(), q).Scan(&name, &n); err != nil {
				t.Fatal(q, err)
			}
			found += n
		}
		return found
	}
	add := func(key string) (s said) {
		t.Helper()
		a := keyed(as("pcom"), key, task, `{"body":"The aardvark"}`)
		if err := json.Unmarshal(a.Body.Bytes(), &s); err != nil || a.Code != 200 {
			t.Fatal(a.Code, a.Body)
		}
		return s
	}
	one, two := add("key-of-one"), add("key-of-two")
	if n := places(); n != 4 {
		t.Fatalf("the text stands in %d places, want two comments and two answers", n)
	}
	as("pcom").want("PATCH", space+one.ID, `{"body":"Better"}`, 200, "")
	as("pman").want("DELETE", space+two.ID, "", 204, "")
	if n := places(); n != 0 {
		t.Errorf("the text still stands in %d places", n)
	}
	// A request that is sent again after that still adds nothing.
	if again := add("key-of-two"); again.ID != two.ID || again.Body != "" {
		t.Errorf("%+v", again)
	}
	if n := places(); n != 0 {
		t.Errorf("the text is back in %d places", n)
	}
}

func TestHistory(t *testing.T) {
	as, conn := world(t, "http_history")
	in := inside + dbtest.One
	pman := as("pman")
	made := taskOf(t, pman.want("POST", in+"/tasks", fmt.Sprintf(`{"project_id":%q,"title":"New"}`, dbtest.ID("priv")), 200, ""))
	task := in + "/tasks/" + made.ID
	pman.want("PATCH", task, `{"base_version":1,"changes":{"title":"Better","description":"Why"}}`, 200, "")
	as("pcon").want("PATCH", task, `{"base_version":2,"changes":{"priority":3,"labels_add":["`+dbtest.ID("used one")+`"]}}`, 200, "")
	pman.want("PATCH", in+"/tasks/"+dbtest.ID("tpriv"), `{"base_version":1,"changes":{"title":"Another task"}}`, 200, "")
	pman.want("POST", task+"/move", `{"status_id":"`+dbtest.ID("dpriv")+`"}`, 200, "")
	as("pcom").want("POST", task+"/comments", `{"body":"secret word"}`, 200, "")

	type history struct {
		Items []struct {
			Seq     int64
			Kind    string
			Actor   string `json:"actor_id"`
			Version *int
			Data    struct {
				Changes     map[string][2]any
				Description bool `json:"description_changed"`
			}
		}
		Next *string `json:"next_cursor"`
	}
	read := func(who, query string) (h history, text string) {
		t.Helper()
		a := as(who).want("GET", task+"/history"+query, "", 200, "")
		if err := json.Unmarshal(a.Body.Bytes(), &h); err != nil {
			t.Fatal(err)
		}
		return h, a.Body.String()
	}
	all, text := read("pview", "")
	var got []string
	for _, e := range all.Items {
		got = append(got, e.Kind)
	}
	if s := strings.Join(got, " "); s != "task.created task.updated task.updated task.updated comment.created" || all.Next != nil || strings.Contains(text, "secret word") {
		t.Fatal(s, text)
	}
	second, third, fourth := all.Items[1], all.Items[2], all.Items[3]
	if second.Data.Changes["title"] != [2]any{"New", "Better"} || !second.Data.Description || *second.Version != 2 || second.Actor != dbtest.ID("pman") {
		t.Errorf("%+v", second)
	}
	if third.Data.Changes["priority"] != [2]any{0.0, 3.0} || third.Data.Changes["label_ids"][1] == nil || third.Actor != dbtest.ID("pcon") {
		t.Errorf("%+v", third)
	}
	if fourth.Data.Changes["status_id"] != [2]any{dbtest.ID("spriv"), dbtest.ID("dpriv")} {
		t.Errorf("%+v", fourth)
	}
	// In pages nothing is missing and nothing comes twice.
	var seqs []int64
	for query := "?limit=2"; query != ""; {
		page, _ := read("pview", query)
		for _, e := range page.Items {
			seqs = append(seqs, e.Seq)
		}
		if query = ""; page.Next != nil {
			query = "?limit=2&cursor=" + *page.Next
		}
	}
	if len(seqs) != 5 || seqs[0] != all.Items[0].Seq || seqs[4] != all.Items[4].Seq {
		t.Error(seqs)
	}
	pman.want("GET", task+"/history?cursor=x", "", 422, `"field":"cursor"`)

	// The task had a past in another project. Only those who see that one see it, and reading the audit log does not help.
	if _, err := conn.Exec(t.Context(), `insert into events (workspace_id, seq, kind, audience, project_id, task_id, via, is_audit, data)
		values ($1, 91, 'task.updated', 'project', $2, $4, 'web', false, '{"hidden": 1}'), ($1, 92, 'task.updated', 'project', $2, $4, 'web', true, '{"hidden": 2}'), ($1, 93, 'task.updated', 'project', $3, $4, 'web', false, '{"other": 1}')`,
		dbtest.One, dbtest.ID("priv"), dbtest.ID("open"), dbtest.ID("topen")); err != nil {
		t.Fatal(err)
	}
	// It is also linked with a task that only pman sees.
	task = in + "/tasks/" + dbtest.ID("topen")
	for who, want := range map[string]int{"pman": 5, "member": 2, "owner": 2, "auditor": 2} {
		if h, text := read(who, ""); len(h.Items) != want {
			t.Errorf("%s sees %d entries, want %d: %s", who, len(h.Items), want, text)
		}
	}
}
