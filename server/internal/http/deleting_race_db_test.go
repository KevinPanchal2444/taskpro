package http

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/KevinPanchal2444/taskpro/server/internal/db"
	"github.com/KevinPanchal2444/taskpro/server/internal/db/dbtest"
	"github.com/KevinPanchal2444/taskpro/server/internal/feed"
)

// waiting returns when so many statements of this database wait for a lock.
func waiting(t *testing.T, conn *pgx.Conn, n int) {
	t.Helper()
	for range 250 {
		if value[int](t, conn, "select count(*) from pg_stat_activity where datname = current_database() and wait_event_type = 'Lock'") >= n {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("not %d statements wait", n)
}

// hold keeps what the statement locks until free is called.
func hold(t *testing.T, name, sql string) (free func()) {
	t.Helper()
	tx, err := dbtest.Look(t, name).Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(t.Context(), sql); err != nil {
		t.Fatal(err)
	}
	return func() {
		if err := tx.Rollback(t.Context()); err != nil {
			t.Error(err)
		}
	}
}

func meanwhile(do func() *httptest.ResponseRecorder) chan *httptest.ResponseRecorder {
	c := make(chan *httptest.ResponseRecorder, 1)
	go func() { c <- do() }()
	return c
}

// What the person does in another tab while the account is deleted comes before or not at all.
func TestNothingComesAfterDeleting(t *testing.T) {
	const there = "select exists (select from workspace_members where user_id = t.id('member') and removed_at is null)"
	for _, c := range []struct{ name, block, method, path, body, wrong string }{
		{"profile", "select 1 from workspace_counters where workspace_id = t.id('one') for update", "PATCH", "/api/v1/me", `{"name":"Zyx Quark"}`,
			"select name <> 'Deleted person' and deleted_at is not null from auth.users where id = t.id('member')"},
		{"invitation", "select 1 from workspace_counters where workspace_id = t.id('two') for update", "POST", "/api/v1/invitations/accept", "", there},
		{"workspace", "insert into workspaces (name, slug) values ('x', 'fresh')", "POST", "/api/v1/workspaces", `{"name":"Fresh","slug":"fresh"}`, there},
	} {
		t.Run(c.name, func(t *testing.T) {
			name := "http_after_deleting_" + c.name
			_, as, exec := administrators(t, name)
			look := dbtest.Look(t, name)
			exec("update auth.instance_settings set who_creates_workspaces = 'everyone'")
			exec("insert into invitations (id, workspace_id, email, role, invited_by, expires_at) values (t.id('inv'), t.id('two'), 'also-member@x.test', 'admin', t.id('other'), now() + interval '1 day')")
			member, tab := as("member"), as("member")
			if c.name == "invitation" {
				token, err := member.s.Accounts.CopyInvitation(uuid.MustParse(dbtest.ID("inv")))
				if err != nil {
					t.Fatal(err)
				}
				c.body = `{"token":"` + token + `","account":"signed_in","signed_in_as":"member@x.test"}`
			}
			remove := func() *httptest.ResponseRecorder { return member.send("POST", deleting, `{"workspaces":[]}`) }
			other := func() *httptest.ResponseRecorder { return tab.send(c.method, c.path, c.body) }
			free := hold(t, name, c.block)
			first, second := other, remove
			if c.name == "profile" { // deleting waits for the counter and already has the person
				first, second = remove, other
			}
			a := meanwhile(first)
			waiting(t, look, 1)
			b := meanwhile(second)
			for range 50 { // the second one waits too, or it is through
				if len(b) == 1 || value[int](t, look, "select count(*) from pg_stat_activity where datname = current_database() and wait_event_type = 'Lock'") > 1 {
					break
				}
				time.Sleep(20 * time.Millisecond)
			}
			free()
			one, two := <-a, <-b
			gone := value[bool](t, look, "select deleted_at is not null from auth.users where id = t.id('member')")
			if gone && value[bool](t, look, c.wrong) {
				t.Errorf("answers %d and %d, and the deleted person is there again", one.Code, two.Code)
			}
			if !gone { // it came first, so deleting works at the next try
				if c.name == "workspace" {
					remove = func() *httptest.ResponseRecorder {
						return member.send("POST", deleting, `{"workspaces":["`+value[string](t, look, "select id::text from workspaces where slug = 'fresh'")+`"]}`)
					}
				}
				if a := remove(); a.Code != 204 {
					t.Errorf("the next try: %d %s", a.Code, a.Body)
				}
			}
			// An upload can take longer than deleting.
			if err := member.s.Accounts.SetAvatar(t.Context(), uuid.MustParse(dbtest.ID("member")), "face", []byte("x")); err != nil {
				t.Error(err)
			}
			if value[bool](t, look, "select avatar_key is not null from auth.users where id = t.id('member')") {
				t.Error("the deleted person has a picture")
			}
		})
	}
}

// Everybody writes their rows first and takes the counter of the workspace last. Deleting and leaving have to do the same.
func TestDeletingWaitsInNoCircle(t *testing.T) {
	export := func(b *browser) *httptest.ResponseRecorder {
		return b.send("POST", inside+dbtest.One+"/exports", `{"kind":"workspace"}`)
	}
	comment := func(b *browser) *httptest.ResponseRecorder {
		r := httptest.NewRequest("POST", inside+dbtest.One+"/tasks/"+dbtest.ID("topen")+"/comments", strings.NewReader(`{"body":"Hello"}`))
		r.RemoteAddr = b.ip + ":1234"
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set(repeatKey, "key-of-this-test")
		r.AddCookie(&http.Cookie{Name: cookieName, Value: b.cookie})
		return send(b.s, r)
	}
	// As purge in the package jobs does it with each batch of tasks.
	clean := func(b *browser) *httptest.ResponseRecorder {
		a := httptest.NewRecorder()
		task := uuid.MustParse(dbtest.ID("tpriv"))
		if err := b.s.DB.Work(context.Background(), func(tx *db.Tx) error {
			if err := tx.DeleteTasks(context.Background(), []uuid.UUID{task}); err != nil {
				return err
			}
			return feed.Add(context.Background(), tx, feed.Origin{Workspace: uuid.MustParse(dbtest.One), Via: "system"}, feed.TaskPurged{Project: uuid.MustParse(dbtest.ID("priv")), Task: task, Key: "PRX-1"})
		}); err != nil {
			a.Code = 503
			a.Body.WriteString(err.Error())
		}
		return a
	}
	for _, c := range []struct {
		name, who, path, body string
		other                 func(*browser) *httptest.ResponseRecorder
	}{
		{"comment", "member", deleting, `{"workspaces":[]}`, comment},
		{"export", "owner", deleting, `{"workspaces":[]}`, export},
		{"cleaning", "owner", deleting, `{"workspaces":[]}`, clean},
		{"leaving", "owner", inside + dbtest.One + "/leave", "", export},
	} {
		t.Run(c.name, func(t *testing.T) {
			name := "http_circle_" + c.name
			_, as, exec := administrators(t, name)
			look := dbtest.Look(t, name)
			exec("update workspace_members set role = 'owner' where workspace_id = t.id('one') and user_id in (t.id('owner'), t.id('member'))")
			exec("insert into task_watchers (workspace_id, project_id, task_id, user_id) values (t.id('one'), t.id('priv'), t.id('tpriv'), t.id('member')) on conflict do nothing")
			member, worker := as("member"), as(c.who)
			free := hold(t, name, "select 1 from workspace_members where user_id = t.id('member') and workspace_id = t.id('one') for no key update")
			gone := meanwhile(func() *httptest.ResponseRecorder { return member.send("POST", c.path, c.body) })
			waiting(t, look, 1)
			done := meanwhile(func() *httptest.ResponseRecorder { return c.other(worker) })
			for range 50 { // until it waits for the counter, or is through because nobody has it
				if len(done) == 1 || value[int](t, look, "select count(*) from pg_stat_activity where datname = current_database() and wait_event_type = 'Lock'") > 1 {
					break
				}
				time.Sleep(20 * time.Millisecond)
			}
			free()
			if a, b := <-gone, <-done; a.Code >= 300 || b.Code >= 300 {
				t.Errorf("%d %s, and the other one %d %s", a.Code, a.Body, b.Code, b.Body)
			}
		})
	}
}

// Otherwise somebody could take the address that a deleted account gets, and nobody could delete that account.
func TestNobodyTakesTheAddressOfADeletedPerson(t *testing.T) {
	_, as, _ := administrators(t, "http_address_of_deleted")
	owner := as("owner")
	address := dbtest.ID("member") + "@deleted.invalid"
	owner.send("POST", inside+dbtest.One+"/invitations", `{"emails":["`+address+`"],"role":"member"}`)
	if has[int](owner, "select count(*) from invitations where email = $1", address) != 0 {
		t.Error("an invitation to " + address)
	}
}
