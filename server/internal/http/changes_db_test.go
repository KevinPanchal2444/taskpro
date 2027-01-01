package http

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/KevinPanchal2444/taskpro/server/internal/access"
	"github.com/KevinPanchal2444/taskpro/server/internal/db"
	"github.com/KevinPanchal2444/taskpro/server/internal/db/dbtest"
	"github.com/KevinPanchal2444/taskpro/server/internal/feed"
)

// space is world with a shorter way to ask in the workspace One.
func space(t *testing.T, name string) (s *Server, conn *pgx.Conn, ask func(who, method, path, body string) *httptest.ResponseRecorder) {
	as, conn := world(t, name)
	return as("owner").s, conn, func(who, method, path, body string) *httptest.ResponseRecorder {
		return as(who).send(method, inside+dbtest.One+path, body)
	}
}

type page struct {
	Epoch  string
	Seq    int64
	More   bool
	Events []feed.Event
}

func pageOf(t *testing.T, a *httptest.ResponseRecorder) (p page) {
	t.Helper()
	if err := json.Unmarshal(a.Body.Bytes(), &p); a.Code != 200 || err != nil {
		t.Errorf("%d %s %v", a.Code, a.Body, err)
	}
	return p
}

func TestChanges(t *testing.T) {
	_, conn, ask := space(t, "changes")
	exec := func(sql string) {
		if _, err := conn.Exec(t.Context(), sql); err != nil {
			t.Fatal(err)
		}
	}
	exec(`insert into events (workspace_id, seq, kind, audience, via) select id, n, 'label.created', 'workspace', 'web' from workspaces, generate_series(101, 601) n where slug = 'one'`)
	exec(`update workspace_counters set last_seq = 601`)
	epoch := pageOf(t, ask("owner", "GET", "/changes?since=601", "")).Epoch
	for _, c := range []struct {
		who, query     string
		newest, status int
		want           string
	}{
		{"owner", "since=601", 601, 200, `{"epoch":"` + epoch + `","seq":601,"more":false,"events":[]}`},
		{"owner", "since=600&epoch=" + epoch, 601, 200, `"person_id":null,"subject_id":null,"version":null,"data":{}}]`},
		{"owner", "since=100", 601, 200, `"seq":600,"more":true,"events":[{"seq":101,`},
		{"owner", "since=602", 601, 410, "feed_expired"}, // an older state than the client's
		{"owner", "since=601&epoch=" + dbtest.ID("before"), 601, 410, "feed_expired"},
		{"owner", "since=601", 2601, 200, `"seq":2601`},
		{"owner", "since=600", 2601, 410, "feed_expired"},
		{"owner", "since=601&epoch=x", 601, 422, `"field":"epoch"`},
		{"owner", "since=-1", 601, 422, `"field":"since"`},
		{"owner", "", 601, 422, `"field":"since"`},
		{"other", "since=601", 601, 404, "not_found"},
		{"gone", "since=601", 601, 404, "not_found"},
	} {
		exec(fmt.Sprint("update workspace_counters set last_seq = ", c.newest))
		if a := ask(c.who, "GET", "/changes?"+c.query, ""); a.Code != c.status || !strings.Contains(a.Body.String(), c.want) {
			t.Errorf("%s, %s, newest %d: want %d %s, got %d %.300s", c.who, c.query, c.newest, c.status, c.want, a.Code, a.Body)
		}
	}
	if p := pageOf(t, ask("owner", "GET", "/changes?since=100", "")); len(p.Events) != 500 {
		t.Errorf("%d events in one answer", len(p.Events))
	}
}

// changer is a request that changes something, by somebody who may.
type changer struct {
	who, path, body string // the path after the workspace, with real ids
	person          string // whom it is about, one of the people in dbtest
	events          string // the kinds in their order
}

// changing has an example for every endpoint declared with change.
var changing = map[string]changer{
	"PATCH " + inWorkspace:                                       {"owner", "", `{"name":"New"}`, "", "workspace.updated"},
	"DELETE " + inWorkspace:                                      {"owner", "", `{"name":"One"}`, "", "workspace.deleted"},
	"POST " + inWorkspace + "/leave":                             {"member", "/leave", "", "member", "member.removed"},
	"PATCH " + inWorkspace + "/members/{user_id}":                {"admin", "/members/" + dbtest.ID("member2"), `{"role":"admin"}`, "member2", "member.role_changed access.changed"},
	"DELETE " + inWorkspace + "/members/{user_id}":               {"admin", "/members/" + dbtest.ID("member2"), "", "member2", "member.removed"},
	"PUT " + inWorkspace + "/owners/{user_id}":                   {"owner", "/owners/" + dbtest.ID("admin"), "", "admin", "member.role_changed access.changed"},
	"DELETE " + inWorkspace + "/owners/{user_id}":                {"owner", "/owners/" + dbtest.ID("owner2"), "", "owner2", "member.role_changed access.changed"},
	"POST " + inWorkspace + "/invitations":                       {"admin", "/invitations", `{"emails":["fresh@x.test"],"role":"member"}`, "", "invitation.created"},
	"POST " + inWorkspace + "/projects":                          {"member", "/projects", `{"key":"NEW","name":"New"}`, "", "project.created"},
	"PATCH " + inWorkspace + "/projects/{id}":                    {"pman", "/projects/" + dbtest.ID("open"), `{"visibility":"private"}`, "", "project.updated project.access_changed"},
	"PATCH " + inWorkspace + "/projects/{id} archive":            {"pman", "/projects/" + dbtest.ID("open"), `{"archived":true}`, "", "project.archived"},
	"PATCH " + inWorkspace + "/projects/{id} back":               {"pman", "/projects/" + dbtest.ID("arch"), `{"archived":false}`, "", "project.unarchived"},
	"PUT " + inWorkspace + "/projects/{id}/members/{user_id} up": {"pman", "/projects/" + dbtest.ID("priv") + "/members/" + dbtest.ID("pcom"), `{"role":"contributor"}`, "pcom", "project.member_changed access.changed"},
	"DELETE " + inWorkspace + "/projects/{id}":                   {"pman", "/projects/" + dbtest.ID("open"), "", "", "project.deleted"},
	"POST " + inWorkspace + "/projects/{id}/restore":             {"pman", "/projects/" + dbtest.ID("dele") + "/restore", "", "", "project.restored"},
	"POST " + inWorkspace + "/projects/{id}/join":                {"admin", "/projects/" + dbtest.ID("priv") + "/join", "", "admin", "project.joined access.changed"},
	"PUT " + inWorkspace + "/projects/{id}/members/{user_id}":    {"pman", "/projects/" + dbtest.ID("priv") + "/members/" + dbtest.ID("member2"), `{"role":"viewer"}`, "member2", "project.member_added access.changed"},
	"DELETE " + inWorkspace + "/projects/{id}/members/{user_id}": {"pman", "/projects/" + dbtest.ID("open") + "/members/" + dbtest.ID("guest"), "", "guest", "project.member_removed access.changed"},
	"POST " + inWorkspace + "/projects/{id}/statuses":            {"pman", "/projects/" + dbtest.ID("open") + "/statuses", `{"name":"New","category":"todo","color":"red"}`, "", "status.created"},
	"PUT " + inWorkspace + "/projects/{id}/statuses/order":       {"pman", "/projects/" + dbtest.ID("open") + "/statuses/order", `{"ids":["` + dbtest.ID("dopen") + `","` + dbtest.ID("sopen") + `"]}`, "", "status.updated status.updated"},
	"PATCH " + inWorkspace + "/statuses/{id}":                    {"pman", "/statuses/" + dbtest.ID("sopen"), `{"category":"done"}`, "", "status.updated"},
	"DELETE " + inWorkspace + "/statuses/{id}":                   {"pman", "/statuses/" + dbtest.ID("sopen") + "?move_to=" + dbtest.ID("dopen"), "", "", "status.deleted"},
	"POST " + inWorkspace + "/tasks":                             {"member", "/tasks", `{"project_id":"` + dbtest.ID("open") + `","title":"New"}`, "", "task.created"},
	"POST " + inWorkspace + "/imports/{id}/start":                {"owner", "/imports/" + dbtest.ID("import one") + "/start", "", "", "import.started"},
	"POST " + inWorkspace + "/imports/{id}/cancel":               {"owner", "/imports/" + dbtest.ID("import one") + "/cancel", "", "", "import.finished"},
	"POST " + inWorkspace + "/exports":                           {"owner", "/exports", `{"kind":"workspace"}`, "", "export.created"},
	"POST " + inWorkspace + "/labels":                            {"member", "/labels", `{"name":"New","color":"red"}`, "", "label.created"},
	"PATCH " + inWorkspace + "/labels/{id}":                      {"admin", "/labels/" + dbtest.ID("unused one"), `{"name":"New"}`, "", "label.updated"},
	"DELETE " + inWorkspace + "/labels/{id}":                     {"admin", "/labels/" + dbtest.ID("used one"), "", "", "label.deleted"},
	"POST " + inWorkspace + "/tasks/{id}/move":                   {"pman", "/tasks/" + dbtest.ID("tpriv") + "/move", `{"status_id":"` + dbtest.ID("dpriv") + `"}`, "", "task.updated"},
	"PATCH " + inWorkspace + "/tasks/{id}":                       {"pman", "/tasks/" + dbtest.ID("tpriv"), `{"base_version":1,"changes":{"title":"New"}}`, "", "task.updated"},
	"POST " + inWorkspace + "/tasks/{id}/comments":               {"pcom", "/tasks/" + dbtest.ID("tpriv") + "/comments", `{"body":"New"}`, "", "comment.created"},
	"POST " + inWorkspace + "/tasks/{id}/files":                  {"owner", "/tasks/" + dbtest.ID("topen") + "/files", `{"file_ids":["` + dbtest.ID("loose one") + `"]}`, "", "file.added"},
	"DELETE " + inWorkspace + "/files/{id}":                      {"pman", "/files/" + dbtest.ID("fpriv"), "", "", "file.removed"},
	"PATCH " + inWorkspace + "/comments/{id}":                    {"owner", "/comments/" + dbtest.ID("copen"), `{"body":"New"}`, "", "comment.updated"},
	"DELETE " + inWorkspace + "/comments/{id}":                   {"pman", "/comments/" + dbtest.ID("cpriv"), "", "", "comment.deleted"},
	"DELETE " + inWorkspace + "/tasks/{id}":                      {"pcon", "/tasks/" + dbtest.ID("tpriv"), "", "", "task.deleted"},
	"POST " + inWorkspace + "/tasks/{id}/restore":                {"pcon", "/tasks/" + dbtest.ID("tpriv") + "/restore", "", "", "task.restored"},
	"POST " + inWorkspace + "/task-types":                        {"admin", "/task-types", `{"name":"New","icon":"flag","color":"red"}`, "", "type.changed"},
	"PATCH " + inWorkspace + "/task-types/{id}":                  {"admin", "/task-types/" + dbtest.ID("type one"), `{"name":"New"}`, "", "type.changed"},
	"POST " + inWorkspace + "/tasks/bulk":                        {"pman", "/tasks/bulk", `{"tasks":[{"id":"` + dbtest.ID("topen") + `"},{"id":"` + dbtest.ID("uopen") + `"}],"changes":{"priority":4}}`, "", "task.updated task.updated"},
	"POST " + inWorkspace + "/tasks/{id}/transfer":               {"owner", "/tasks/" + dbtest.ID("topen") + "/transfer", `{"project_id":"` + dbtest.ID("look") + `"}`, "", "task.moved_out task.moved_in"},
	"POST " + inWorkspace + "/tasks/{id}/links":                  {"pman", "/tasks/" + dbtest.ID("topen") + "/links", `{"kind":"duplicates","task_id":"` + dbtest.ID("tpriv") + `"}`, "", "task.linked task.linked"},
	"DELETE " + inWorkspace + "/links/{id}":                      {"pman", "/links/LINK", "", "", "task.unlinked task.unlinked"},
	"POST " + inWorkspace + "/fields":                            {"admin", "/fields", `{"name":"New","kind":"text"}`, "", "field.changed"},
	"PATCH " + inWorkspace + "/fields/{id}":                      {"admin", "/fields/" + dbtest.ID("field one"), `{"name":"Other"}`, "", "field.changed"},
	"PUT " + inWorkspace + "/projects/{id}/fields/{field_id}":    {"owner", "/projects/" + dbtest.ID("open") + "/fields/" + dbtest.ID("field one"), `{"position":5,"required":true}`, "", "field.changed"},
	"DELETE " + inWorkspace + "/projects/{id}/fields/{field_id}": {"owner", "/projects/" + dbtest.ID("open") + "/fields/" + dbtest.ID("field one"), "", "", "field.changed"},
	"POST " + inWorkspace + "/notifications/read":                {"owner", "/notifications/read", `{"all":true}`, "owner", "notification.read"},
	"POST " + inWorkspace + "/views":                             {"guest", "/views", `{"name":"Mine","layout":"list","query":{"filter":[],"sort":[],"columns":[]}}`, "guest", "view.changed"},
	"PATCH " + inWorkspace + "/views/{id}":                       {"owner", "/views/" + dbtest.ID("private open"), `{"name":"New"}`, "owner", "view.changed"},
	"DELETE " + inWorkspace + "/views/{id}":                      {"owner", "/views/" + dbtest.ID("private open"), "", "owner", "view.changed"},
	"POST " + inWorkspace + "/webhooks":                          {"admin", "/webhooks", `{"url":"https://x.test","event_kinds":["task.created"]}`, "", "webhook.created"},
	"PATCH " + inWorkspace + "/webhooks/{id}":                    {"admin", "/webhooks/" + dbtest.ID("hook one"), `{"enabled":false}`, "", "webhook.updated"},
	"DELETE " + inWorkspace + "/webhooks/{id}":                   {"admin", "/webhooks/" + dbtest.ID("hook one"), "", "", "webhook.deleted"},
	"POST " + inWorkspace + "/webhooks/{id}/secret":              {"pman", "/webhooks/" + dbtest.ID("hopen") + "/secret", "", "", "webhook.updated"},
	"POST " + inWorkspace + "/webhooks/{id}/test":                {"pman", "/webhooks/" + dbtest.ID("hpriv") + "/test", "", "", "webhook.tested"},
	"POST " + inWorkspace + "/roles":                             {"admin", "/roles", `{"scope":"workspace","name":"New","permissions":["workspace.read"]}`, "", "role.created"},
	"PATCH " + inWorkspace + "/roles/{id}":                       {"owner", "/roles/" + dbtest.ID("role newcomer"), `{"permissions":["workspace.read","views.own"]}`, "", "role.updated access.changed"},
	"DELETE " + inWorkspace + "/roles/{id}":                      {"owner", "/roles/" + dbtest.ID("role spare"), "", "", "role.deleted"},
	"DELETE " + inWorkspace + "/roles/{id} and replace":          {"owner", "/roles/" + dbtest.ID("role newcomer") + "?move_to=guest", "", "", "role.deleted access.changed member.role_changed"},
	"DELETE " + inWorkspace + "/invitations/{id}":                {"admin", "/invitations/" + dbtest.ID("invitation one"), "", "", "invitation.cancelled"},
}

// sentTo reads the columns "Sent to" and "Audit" of the plan, which TestKindsAreWrittenDown compares with the code.
func sentTo(t *testing.T) (audience map[string]string, audited map[string]bool) {
	t.Helper()
	text, err := os.ReadFile("../feed/testdata/events.txt")
	if err != nil {
		t.Fatal(err)
	}
	audience, audited = map[string]string{}, map[string]bool{}
	for line := range strings.Lines(string(text)) {
		if f := strings.Split(line, " | "); len(f) == 5 {
			audience[f[0]], audited[f[0]] = f[1], f[2] == "yes"
		}
	}
	return audience, audited
}

func TestEveryChangeSendsItsEvents(t *testing.T) {
	const every = "POST " + inWorkspace + "/every-kind"
	examples := map[string]changer{every: {"admin", "/every-kind", "", "member2",
		"workspace.updated member.joined member.role_changed member.removed access.changed invitation.created invitation.cancelled workspace.deleted"}}
	for pattern, e := range changing {
		examples[pattern] = e
	}
	plain, _ := newServer()
	for pattern := range plain.endpoints {
		_, quiet := plain.withoutEvent[pattern]
		if _, ok := examples[pattern]; !ok && !quiet && strings.Contains(pattern, " "+inWorkspace) && !strings.HasPrefix(pattern, "GET ") {
			t.Errorf("%s has no example in the map changing", pattern)
		}
	}
	audience, audited := sentTo(t)
	for kind, marked := range audited {
		done := auditedElsewhere[kind] != ""
		for _, e := range changing {
			done = done || slices.Contains(strings.Fields(e.events), kind)
		}
		if marked && !done {
			t.Errorf("%s belongs into the audit log, and no test does what it is about", kind)
		}
	}
	n := 0
	for pattern, e := range examples {
		n++
		t.Run(strings.Replace(pattern, inWorkspace, "", 1), func(t *testing.T) {
			s, conn, ask := space(t, fmt.Sprint("events_", n))
			change(s, "POST", "/every-kind", access.WorkspaceManage, func(ctx context.Context, tx *db.Tx, _ *struct{}) (*struct{}, error) {
				person, invitation := uuid.MustParse(dbtest.ID("member2")), uuid.New()
				return nil, feed.Add(ctx, tx, s.sentFrom(ctx), feed.WorkspaceUpdated{}, feed.MemberJoined{Person: person}, feed.MemberRoleChanged{Person: person},
					feed.MemberRemoved{Person: person}, feed.AccessChanged{Person: person}, feed.InvitationCreated{Invitation: invitation},
					feed.InvitationCancelled{Invitation: invitation}, feed.WorkspaceDeleted{})
			})
			if strings.HasSuffix(pattern, "/tasks/{id}/restore") {
				if _, err := conn.Exec(t.Context(), "update tasks set deleted_at = now() where id = $1", dbtest.ID("tpriv")); err != nil {
					t.Fatal(err)
				}
			}
			if _, step, ok := strings.Cut(pattern, "/imports/{id}/"); ok {
				if _, err := conn.Exec(t.Context(), "update imports set state = $1", map[string]string{"start": "ready", "cancel": "running"}[step]); err != nil {
					t.Fatal(err)
				}
			}
			link := value[string](t, conn, "select id::text from task_links where kind = 'relates'") // the one between the open and the private project
			if a := ask(e.who, strings.Fields(pattern)[0], strings.Replace(e.path, "LINK", link, 1), e.body); a.Code >= 300 {
				t.Errorf("%s: %d %s", pattern, a.Code, a.Body)
			}
			var kinds string
			if err := conn.QueryRow(t.Context(), "select coalesce(string_agg(kind, ' ' order by seq), '') from events where workspace_id = $1 and seq > 100 and actor_id = $2",
				dbtest.One, dbtest.ID(e.who)).Scan(&kinds); err != nil || kinds != e.events {
				t.Errorf("%s: wrote %q, want %q %v", pattern, kinds, e.events, err)
			}
			// What is marked stands in the audit log: who did it, how and from where.
			var marked, entries []string
			for _, kind := range strings.Fields(e.events) {
				if audited[kind] && kind != "workspace.deleted" && pattern != every { // of a deleted workspace nobody reads it
					marked = append(marked, kind)
				}
			}
			if marked != nil {
				var log auditPage
				if err := json.Unmarshal(ask("auditor", "GET", "/audit", "").Body.Bytes(), &log); err != nil {
					t.Fatal(err)
				}
				for _, entry := range slices.Backward(log.Items) {
					if entry.Seq > 100 {
						entries = append(entries, entry.Kind)
						if entry.Actor == nil || *entry.Actor.Name != e.who || entry.Via != "web" || entry.Address != "192.0.2.7" || e.person != "" && (entry.Person == nil || *entry.Person.Name != e.person) {
							t.Errorf("%s: the entry %+v", pattern, entry)
						}
					}
				}
				if !slices.Equal(entries, marked) {
					t.Errorf("%s: %q in the audit log, want %q", pattern, entries, marked)
				}
			}
			project := dbtest.ID("open")
			if strings.Contains(e.path, dbtest.ID("priv")) || strings.Contains(e.path, dbtest.ID("tpriv")) || strings.Contains(e.path, dbtest.ID("cpriv")) || strings.Contains(e.path, dbtest.ID("fpriv")) || strings.Contains(e.events, "linked") {
				project = dbtest.ID("priv")
			}
			for _, reader := range []string{"owner", "admin", "auditor", "member", "member2", "guest", "pman", "pcom"} {
				var stays bool // after leaving or deleting the workspace nobody can ask any more
				if err := conn.QueryRow(t.Context(), `select exists (select 1 from workspace_members m join workspaces w on w.id = m.workspace_id
				where w.id = $1 and w.deleted_at is null and m.user_id = $2 and m.removed_at is null)`, dbtest.One, dbtest.ID(reader)).Scan(&stays); err != nil {
					t.Fatal(err)
				}
				a := ask(reader, "GET", "/changes?since=100", "")
				if !stays {
					if a.Code != 404 {
						t.Errorf("%s: %s, who is no longer there, gets %d %s", pattern, reader, a.Code, a.Body)
					}
					continue
				}
				var want, got []string
				for _, kind := range strings.Fields(e.events) {
					// Whoever may read the audit log gets what stands in it, also about projects they cannot see.
					audits, sees := audited[kind] && dbtest.InWorkspace(reader)["audit.read"], false
					if audience[kind] == "project" {
						sees = ask(reader, "GET", "/projects/"+project, "").Code == 200
					}
					if audits || map[string]bool{"workspace": true, "members": dbtest.People[reader].Role != "guest", "person": reader == e.person, "project": sees}[audience[kind]] {
						want = append(want, kind)
					}
				}
				for _, event := range pageOf(t, a).Events {
					got = append(got, event.Kind)
				}
				if !slices.Equal(got, want) {
					t.Errorf("%s: %s gets %q, want %q", pattern, reader, got, want)
				}
			}
		})
	}
}

// The promise that nobody misses a change, through the endpoints: four people change tasks, others fetch meanwhile.
func TestNobodyMissesAChange(t *testing.T) {
	s, conn, ask := space(t, "http_feed")
	change(s, "POST", "/touch", access.WorkspaceManage, func(ctx context.Context, tx *db.Tx, in *name) (*struct{}, error) {
		if _, err := tx.Exec(ctx, "update tasks set title = $1 where id = $2", in.Body.Name, dbtest.ID("topen")); err != nil {
			return nil, err
		}
		if err := feed.Add(ctx, tx, s.sentFrom(ctx), feed.AccessChanged{Person: uuid.MustParse(dbtest.ID("guest"))}, feed.WorkspaceUpdated{}); err != nil {
			return nil, err
		}
		if in.Body.Name == "0" {
			return nil, Fault{Code: Conflict} // is taken back, with its number
		}
		return nil, nil
	})
	var writers, readers sync.WaitGroup
	for _, who := range []string{"owner", "owner2", "admin", "admin2"} {
		writers.Go(func() {
			for i := range 100 {
				if a := ask(who, "POST", "/touch", fmt.Sprintf(`{"name":"%d"}`, i%10)); a.Code != 204 && a.Code != 409 {
					t.Errorf("%d %s", a.Code, a.Body)
				}
			}
		})
	}
	done, people := make(chan struct{}), []string{"guest", "member"}
	got := make([][]int64, len(people))
	for i, who := range people {
		readers.Go(func() {
			for last, ending := int64(100), false; ; time.Sleep(20 * time.Millisecond) {
				p := pageOf(t, ask(who, "GET", fmt.Sprint("/changes?since=", last), ""))
				for _, e := range p.Events {
					got[i] = append(got[i], e.Seq)
				}
				if ending && !p.More || t.Failed() {
					return
				}
				last = p.Seq
				select {
				case <-done:
					ending = true // once more, for what came with the last commit
				default:
				}
			}
		})
	}
	writers.Wait()
	close(done)
	readers.Wait()
	for i, who := range people {
		rows, _ := conn.Query(t.Context(), "select seq from events where workspace_id = $1 and seq > 100 and (audience = 'workspace' or person_id = $2) order by seq", dbtest.One, dbtest.ID(who))
		want, err := pgx.CollectRows(rows, pgx.RowTo[int64])
		if err != nil || len(want) != 360*(2-i) || !slices.Equal(got[i], want) {
			t.Errorf("%s got %d events of %d, or in another order: %v", who, len(got[i]), len(want), err)
		}
	}
}

// An open stream hears of a change in the same moment, and does not hold up the stop of the server.
func TestStreams(t *testing.T) {
	s, conn, ask := space(t, "http_streams")
	s.mux.HandleFunc("GET /stream", func(w http.ResponseWriter, r *http.Request) {
		s.streams.Serve(w, r, uuid.MustParse(dbtest.One), uuid.MustParse(dbtest.ID("owner")))
	})
	change(s, "POST", "/touch", access.WorkspaceManage, func(ctx context.Context, tx *db.Tx, _ *struct{}) (*struct{}, error) {
		return nil, feed.Add(ctx, tx, s.sentFrom(ctx), feed.WorkspaceUpdated{})
	})
	open := func(client *http.Client, address string) *bufio.Reader {
		t.Helper()
		answer, err := client.Get(address)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = answer.Body.Close() })
		lines := bufio.NewReader(answer.Body)
		if line, err := lines.ReadString('\n'); line != ": open\n" {
			t.Fatal(line, err)
		}
		return lines
	}
	unwatched := listen(s) // without Run, so only the change itself can wake the stream
	t.Cleanup(unwatched.CloseClientConnections)
	lines := open(unwatched.Client(), unwatched.URL+"/stream")
	heard := make(chan string, 1)
	go func() {
		_, _ = lines.ReadString('\n')
		line, _ := lines.ReadString('\n')
		heard <- line
	}()
	// A change that fails only at its commit was never there, and the next one gets its number.
	exec := func(sql string) {
		t.Helper()
		if _, err := conn.Exec(t.Context(), sql); err != nil {
			t.Fatal(err)
		}
	}
	exec(`create function public.refuse() returns trigger language plpgsql as $$ begin raise 'not now'; end $$;
		grant execute on function public.refuse() to public;
		create constraint trigger refuse after insert on events deferrable initially deferred for each row execute function public.refuse()`)
	if a := ask("owner", "POST", "/touch", ""); a.Code != 500 {
		t.Fatal(a.Code, a.Body)
	}
	select {
	case line := <-heard:
		t.Fatalf("heard %q of a change that was not saved", line)
	case <-time.After(200 * time.Millisecond):
	}
	exec("drop trigger refuse on events")
	if a := ask("owner", "POST", "/touch", ""); a.Code != 204 {
		t.Fatal(a.Code, a.Body)
	}
	select {
	case line := <-heard:
		if line != "data: {\"seq\": 101}\n" {
			t.Errorf("heard %q", line)
		}
	case <-time.After(5 * time.Second):
		t.Error("the stream was not woken")
	}
	for name, start := range map[string]func(*Server) (*http.Client, func() error, string){
		"plain": func(s *Server) (*http.Client, func() error, string) {
			_, client, stop := run(t, s)
			return client, stop, "http://example.com/stream"
		},
		"encrypted": func(s *Server) (*http.Client, func() error, string) {
			_, _, client, stop := runEncrypted(t, s, nil)
			return client, stop, "https://example.com/stream"
		},
	} {
		s := newServerWith(Parts{Log: s.Log, DB: s.DB})
		s.mux.HandleFunc("GET /stream", func(w http.ResponseWriter, r *http.Request) {
			s.streams.Serve(w, r, uuid.MustParse(dbtest.One), uuid.MustParse(dbtest.ID("owner")))
		})
		client, stop, address := start(s)
		lines := open(client, address)
		rest := make(chan error, 1)
		go func() { _, err := io.Copy(io.Discard, lines); rest <- err }() // the network in memory waits for the reader
		began := time.Now()
		if err := stop(); err != nil || time.Since(began) > 5*time.Second {
			t.Errorf("%s: stopped after %v: %v", name, time.Since(began), err)
		}
		if err := <-rest; err != nil {
			t.Errorf("%s: the stream was cut off instead of ended: %v", name, err)
		}
	}
}

// The live connection of a workspace: who gets one, how many, and when it ends.
func TestLiveConnection(t *testing.T) {
	as, conn := world(t, "http_live")
	s := as("owner").s
	watching, stop := context.WithCancel(t.Context())
	defer stop()
	go s.streams.Watch(watching)
	server := listen(s)
	defer server.Close()
	defer server.CloseClientConnections()
	open := func(who, workspace string) (*http.Response, *bufio.Reader) {
		t.Helper()
		r, _ := http.NewRequestWithContext(t.Context(), "GET", server.URL+inside+workspace+"/stream", nil)
		r.Header.Set("Cookie", cookieName+"="+who)
		answer, err := server.Client().Do(r)
		if err != nil {
			t.Fatal(err)
		}
		return answer, bufio.NewReader(answer.Body)
	}
	refused := func(who, workspace string, status int) {
		t.Helper()
		answer, _ := open(who, workspace)
		defer func() { _ = answer.Body.Close() }()
		if answer.StatusCode != status {
			t.Errorf("%s: %d, want %d", who, answer.StatusCode, status)
		}
	}
	refused("other", dbtest.One, 404)
	refused("gone", dbtest.One, 404)
	refused("member", dbtest.Two, 404)
	refused("member", "x", 404)

	// Ten for each person, and one more as soon as one is closed.
	var tabs []*http.Response
	for range 10 {
		answer, _ := open("member", dbtest.One)
		if tabs = append(tabs, answer); answer.StatusCode != 200 || answer.Header.Get("Content-Type") != "text/event-stream" {
			t.Fatal(answer.StatusCode, answer.Header)
		}
	}
	refused("member", dbtest.One, 429)
	guest, guests := open("guest", dbtest.One)
	owner, owners := open("owner", dbtest.One)
	other, others := open("other", dbtest.Two)
	for _, a := range []*http.Response{guest, owner, other} {
		defer func() { _ = a.Body.Close() }()
	}
	_ = tabs[0].Body.Close()
	for wait := 0; ; wait++ {
		answer, _ := open("member", dbtest.One)
		_ = answer.Body.Close()
		if answer.StatusCode == 200 {
			break
		}
		if wait == 100 {
			t.Fatal("no place after one was closed")
		}
		time.Sleep(20 * time.Millisecond)
	}
	// They take none of the places for requests.
	if n := len(s.places); n != 0 {
		t.Errorf("%d places are taken", n)
	}

	ends := func(lines *bufio.Reader) chan error {
		end := make(chan error, 1)
		go func() { _, err := io.Copy(io.Discard, lines); end <- err }()
		return end
	}
	guestEnds, ownerEnds, otherEnds := ends(guests), ends(owners), ends(others)
	stays := func(what string, end chan error) {
		t.Helper()
		select {
		case err := <-end:
			t.Fatalf("%s: ended with %v", what, err)
		case <-time.After(1200 * time.Millisecond):
		}
	}
	leaves := func(what string, end chan error) {
		t.Helper()
		select {
		case err := <-end:
			if err != nil {
				t.Errorf("%s: cut off instead of ended: %v", what, err)
			}
		case <-time.After(3 * time.Second):
			t.Fatalf("%s: still open", what)
		}
	}
	// A change of the project of a guest ends nothing. Being removed does.
	as("owner").want("POST", inside+dbtest.One+"/labels", `{"name":"New","color":"red"}`, 200, "")
	stays("the guest after a change", guestEnds)
	as("owner").want("DELETE", inside+dbtest.One+"/members/"+dbtest.ID("guest"), "", 204, "")
	leaves("the guest who was removed", guestEnds)
	stays("the owner", ownerEnds)
	// As another process does it.
	if _, err := conn.Exec(t.Context(), "update workspaces set deleted_at = now() where id = $1; ", dbtest.One); err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Exec(t.Context(), "update workspace_counters set last_seq = last_seq + 1 where workspace_id = $1", dbtest.One); err != nil {
		t.Fatal(err)
	}
	leaves("the owner of a deleted workspace", ownerEnds)
	stays("somebody in another workspace", otherEnds)
	for _, tab := range tabs {
		_ = tab.Body.Close()
	}
}
