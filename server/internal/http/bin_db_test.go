package http

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/KevinPanchal2444/taskpro/server/internal/db/dbtest"
)

func TestBin(t *testing.T) {
	as, conn := world(t, "http_bin")
	in, project := inside+dbtest.One, dbtest.ID("open")
	pcon := as("member")
	add := func(title, parent string) string {
		t.Helper()
		body := fmt.Sprintf(`{"project_id":%q,"title":%q}`, project, title)
		if parent != "" {
			body = strings.Replace(body, "{", `{"parent_id":"`+parent+`",`, 1)
		}
		return taskOf(t, pcon.want("POST", in+"/tasks", body, 200, "")).ID
	}
	root := add("root", "")
	early, middle, other := add("early", root), add("middle", root), add("other", root)
	low := add("low", middle)
	alive := func() string {
		t.Helper()
		var titles []string
		for _, s := range listOf(t, pcon, `{"filter":[{"field":"project","op":"in","values":["`+project+`"]}]}`).Items {
			titles = append(titles, s.Title)
		}
		slices.Sort(titles)
		return strings.Join(titles, " ")
	}
	binned := func(query string) (titles string, next *string) {
		t.Helper()
		var page struct {
			Items []struct {
				Title string
				At    *string `json:"deleted_at"`
				By    string  `json:"deleted_by"`
			}
			Next *string `json:"next_cursor"`
		}
		if err := json.Unmarshal(as("guest").want("GET", in+"/projects/"+project+"/bin"+query, "", 200, "").Body.Bytes(), &page); err != nil {
			t.Fatal(err)
		}
		var all []string
		for _, i := range page.Items {
			if all = append(all, i.Title); i.At == nil || i.By != dbtest.ID("member") {
				t.Errorf("%+v", i)
			}
		}
		return strings.Join(all, " "), page.Next
	}

	pcon.want("DELETE", in+"/tasks/"+early, "", 200, `"count":1`)
	gone := func(parent string) string { return `member task.deleted project web {"parent_id": ` + parent + `}` }
	wantEvents(t, conn, gone(`"`+root+`"`))
	pcon.want("GET", in+"/tasks/"+root, "", 200, `"subtasks":2,"subtasks_done":0`)
	pcon.want("DELETE", in+"/tasks/"+root, "", 200, `"count":4`)
	wantEvents(t, conn, gone("null"), gone(`"`+root+`"`), gone(`"`+root+`"`), gone(`"`+middle+`"`))
	pcon.want("DELETE", in+"/tasks/"+root, "", 200, `"count":0`) // sent twice

	// It counts nowhere, and nothing about it can be edited. Whoever has a link still sees it.
	if got := alive(); got != "second secret plan open" {
		t.Errorf("alive: %s", got)
	}
	pcon.want("POST", in+"/tasks/board", `{"project_id":"`+project+`"}`, 200, `"total":2`)
	pcon.want("GET", in+"/tasks/"+middle, "", 200, `"version":2`)
	for _, c := range []struct {
		method, path, body string
		status             int
		part               string
	}{
		{"PATCH", "/tasks/" + root, `{"base_version":2,"changes":{"title":"x"}}`, 404, `"not_found"`},
		{"POST", "/tasks/" + root + "/move", `{}`, 404, `"not_found"`},
		{"POST", "/tasks", `{"project_id":"` + project + `","title":"x","parent_id":"` + root + `"}`, 422, `"field":"parent_id","code":"unknown"`},
	} {
		pcon.want(c.method, in+c.path, c.body, c.status, c.part)
	}

	// The last ones first, in pages.
	whole, _ := binned("")
	if got := strings.Fields(whole); len(got) != 5 || got[4] != "early" {
		t.Errorf("in the bin: %s", whole)
	}
	var pages []string
	for query := "?limit=2"; query != ""; {
		titles, next := binned(query)
		pages = append(pages, titles)
		if query = ""; next != nil {
			query = "?limit=2&cursor=" + *next
		}
	}
	if strings.Join(pages, " ") != whole {
		t.Errorf("in pages: %q, want %q", pages, whole)
	}
	pcon.want("GET", in+"/projects/"+project+"/bin?cursor=x", "", 422, `"field":"cursor"`)

	// Without its parent a subtask comes back as a task at the top, with what lies below it.
	pcon.want("POST", in+"/tasks/"+middle+"/restore", "", 200, `"parent_id":null`)
	wantEvents(t, conn, `member task.restored project web {"changes": {"parent_id": ["`+root+`", null]}}`, "member task.restored project web")
	pcon.want("GET", in+"/tasks/"+low, "", 200, `"parent_id":"`+middle+`"`)
	// The parent brings back only what went with it. The one deleted before stays, and finds its place again later.
	pcon.want("POST", in+"/tasks/"+root+"/restore", "", 200, `"deleted_at":null`)
	if got := alive(); got != "low middle other root second secret plan open" {
		t.Errorf("alive: %s", got)
	}
	pcon.want("GET", in+"/tasks/"+other, "", 200, `"parent_id":"`+root+`"`)
	pcon.want("POST", in+"/tasks/"+early+"/restore", "", 200, `"parent_id":"`+root+`"`)
	pcon.want("POST", in+"/tasks/"+early+"/restore", "", 200, `"parent_id":"`+root+`"`) // sent twice
	wantEvents(t, conn, "member task.restored project web", "member task.restored project web", "member task.restored project web")

	// An edit that began before all this is still merged.
	pcon.want("PATCH", in+"/tasks/"+middle, `{"base_version":1,"changes":{"title":"Middle"}}`, 200, "")
	pcon.want("PATCH", in+"/tasks/"+middle, `{"base_version":1,"changes":{"parent_id":"`+other+`"}}`, 409, `"field":"parent_id"`)

	// For good: only what is in the bin, and only by those who may.
	pman := as("pman")
	pman.want("POST", in+"/tasks/"+low+"/purge", "", 422, `"code":"not_in_bin"`)
	pcon.want("DELETE", in+"/tasks/"+low, "", 200, `"count":1`)
	pcon.want("POST", in+"/tasks/"+low+"/purge", "", 403, `"forbidden"`)
	pman.want("POST", in+"/tasks/"+low+"/purge", "", 204, "")
	if got := value[string](t, conn, "select concat_ws(' ', kind, queue, args) from river.river_job"); got !=
		fmt.Sprintf(`purge_tasks default {"via": "web", "task": "%s", "person": "%s", "workspace": "%s"}`, low, dbtest.ID("pman"), dbtest.One) {
		t.Error(got)
	}

	if _, err := conn.Exec(t.Context(), "alter table tasks disable trigger user; update tasks set deleted_at = now() - interval '31 days' where deleted_at is not null; alter table tasks enable trigger user"); err != nil {
		t.Fatal(err)
	}
	pcon.want("POST", in+"/tasks/"+low+"/restore", "", 422, `"code":"too_old"`)
}

// Some delete and restore a task while others add subtasks to it. In the end no task is alive below one in the bin.
func TestBinAtTheSameMoment(t *testing.T) {
	as, conn := world(t, "http_bin_at_once")
	in, project := inside+dbtest.One, dbtest.ID("open")
	root := in + "/tasks/" + dbtest.ID("topen")
	var all sync.WaitGroup
	for i, who := range []string{"member", "member2", "pman", "pcon", "guest", "admin", "owner", "both"} {
		b := as(who)
		all.Go(func() {
			added := i%4 < 2
			for n := 0; n < 25 || !added && n < 1000; n++ { // on a busy computer all of the first ones can meet a task in the bin
				status := 0
				switch i % 4 {
				case 0:
					status = b.send("DELETE", root, "").Code
				case 1:
					status = b.send("POST", root+"/restore", "").Code
				default:
					status = b.send("POST", in+"/tasks", `{"project_id":"`+project+`","title":"x","parent_id":"`+dbtest.ID("topen")+`"}`).Code
				}
				added = added || status == 200
				if status != 200 && (status != 422 || i%4 < 2) {
					t.Errorf("%s: %d", who, status)
				}
			}
			if i%4 == 0 {
				b.send("POST", root+"/restore", "")
			}
		})
	}
	all.Wait()
	if n := value[int](t, conn, "select count(*) from tasks c join tasks p on p.id = c.parent_id where c.deleted_at is null and p.deleted_at is not null"); n != 0 {
		t.Errorf("%d tasks are alive below one in the bin", n)
	}
	made, binned := value[int](t, conn, "select count(*) from tasks where title = 'x'"), value[int](t, conn, "select count(*) from events where kind = 'task.deleted'")
	if made == 0 || binned == 0 {
		t.Errorf("%d added, %d deleted: this proves nothing", made, binned)
	}
}
