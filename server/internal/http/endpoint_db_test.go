package http

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/KevinPanchal2444/taskpro/server/internal/access"
	"github.com/KevinPanchal2444/taskpro/server/internal/db"
	"github.com/KevinPanchal2444/taskpro/server/internal/db/dbtest"
	"github.com/KevinPanchal2444/taskpro/server/internal/feed"
	"github.com/KevinPanchal2444/taskpro/server/internal/identity"
)

func TestMain(m *testing.M) { dbtest.Main(m) }

type name struct {
	Body struct {
		Name string `json:"name"`
	}
}

// The endpoints of a workspace ask the database for the permission, in the transaction of the change.
func TestEndpointsOfAWorkspace(t *testing.T) {
	d, admin := dbtest.Open(t, "endpoints")
	dbtest.Fill(t, admin)
	log := &lines{}
	s := newServerWith(Parts{Log: slog.New(slog.NewJSONHandler(log, nil)), DB: d, Session: func(_ context.Context, token string) (Session, error) {
		return Session{UserID: uuid.MustParse(dbtest.ID(token))}, nil
	}})
	broken := errors.New("broken")
	silent := func(after error) func(context.Context, *db.Tx, *name) (*name, error) {
		return func(ctx context.Context, tx *db.Tx, in *name) (*name, error) {
			if _, err := tx.Exec(ctx, "update workspaces set name = $1 where id = app.workspace_id()", in.Body.Name); err != nil {
				return nil, err
			}
			return in, after
		}
	}
	rename := func(after error) func(context.Context, *db.Tx, *name) (*name, error) {
		return func(ctx context.Context, tx *db.Tx, in *name) (*name, error) {
			out, err := silent(nil)(ctx, tx, in)
			if err == nil {
				err = feed.Add(ctx, tx, s.sentFrom(ctx), feed.WorkspaceUpdated{Name: &[2]string{"", in.Body.Name}})
			}
			return out, cmp.Or(err, after)
		}
	}
	change(s, "PATCH", "/trial", access.WorkspaceManage, rename(nil))
	change(s, "POST", "/trial/silent", access.WorkspaceManage, silent(nil))
	change(s, "POST", "/trial/unchanged", access.WorkspaceManage, silent(feed.ErrUnchanged))
	changeWithoutEvent(s, "POST", "/trial/quiet", access.WorkspaceManage, "a test", silent(nil))
	change(s, "PUT", "/trial", access.WorkspaceManage, rename(broken))
	change(s, "POST", "/trial/busy", access.WorkspaceManage, rename(db.ErrBusy))
	change(s, "POST", "/trial/away", access.WorkspaceManage, rename(db.ErrNotThere))
	change(s, "POST", "/trial/typo", access.WorkspaceManage, rename(identity.Invalid{{Field: "name", Code: "invalid", Message: "Another one"}}))
	read(s, "/trial", access.WorkspaceRead, func(ctx context.Context, tx *db.Tx, _ *struct{}) (*name, error) {
		var out name
		return &out, tx.QueryRow(ctx, "select name from workspaces where id = app.workspace_id()").Scan(&out.Body.Name)
	})
	read(s, "/trial/write", access.WorkspaceRead, func(ctx context.Context, tx *db.Tx, _ *struct{}) (*struct{}, error) {
		_, err := tx.Exec(ctx, "update workspaces set name = 'Never' where id = app.workspace_id()")
		return nil, err
	})
	change(s, "POST", "/trial/json", access.WorkspaceManage, func(ctx context.Context, tx *db.Tx, in *name) (*struct{}, error) {
		_, err := tx.Exec(ctx, "select $1::jsonb", in.Body)
		return nil, err
	})
	type list struct {
		Body struct {
			Items []string `json:"items"`
		}
	}
	read(s, "/trial/list", access.WorkspaceRead, func(context.Context, *db.Tx, *struct{}) (*list, error) { return &list{}, nil })
	at := func(workspace string) string { return "/api/v1/workspaces/" + workspace + "/trial" }
	for _, c := range []struct {
		who, method, path, body string
		status                  int
		answer                  string
	}{
		{"owner", "GET", at(dbtest.One), "", 200, `{"name":"One"}`},
		{"guest", "GET", at(dbtest.One), "", 200, `{"name":"One"}`},
		{"other", "GET", at(dbtest.One), "", 404, "not_found"},
		{"gone", "GET", at(dbtest.One), "", 404, "not_found"},
		{"owner", "GET", at(dbtest.Two), "", 404, "not_found"},
		{"owner", "GET", at(dbtest.ID("nothing")), "", 404, "not_found"},
		{"owner", "GET", at("one"), "", 404, "not_found"},
		{"member", "PATCH", at(dbtest.One), `{"name":"Mine"}`, 403, "forbidden"},
		{"other", "PATCH", at(dbtest.One), `{"name":"Mine"}`, 404, "not_found"},
		{"owner", "PUT", at(dbtest.One), `{"name":"Lost"}`, 500, "internal"},
		{"owner", "POST", at(dbtest.One) + "/busy", `{"name":"Lost"}`, 503, "busy"},
		{"owner", "POST", at(dbtest.One) + "/away", `{"name":"Lost"}`, 503, "busy"},
		{"owner", "PATCH", at(dbtest.One), `{"name":"a\u0000b"}`, 422, "validation_failed"},
		{"owner", "GET", at(dbtest.One) + "/write", "", 500, "internal"},
		{"owner", "POST", at(dbtest.One) + "/json", `{"name":"a\u0000b"}`, 422, "validation_failed"},
		{"owner", "POST", at(dbtest.One) + "/typo", `{"name":"Lost"}`, 422, `"field":"name"`},
		{"owner", "GET", at(dbtest.One) + "/list", "", 200, `{"items":[]}`},
		{"owner", "POST", at(dbtest.One) + "/silent", `{"name":"Lost"}`, 500, "internal"},
		{"owner", "POST", at(dbtest.One) + "/unchanged", `{"name":"Lost"}`, 200, `{"name":"Lost"}`},
		{"owner", "GET", at(dbtest.One), "", 200, `{"name":"One"}`},
		{"owner", "POST", at(dbtest.One) + "/quiet", `{"name":"Quiet"}`, 200, `{"name":"Quiet"}`},
		{"owner", "GET", at(dbtest.One), "", 200, `{"name":"Quiet"}`},
		{"owner", "PATCH", at(dbtest.One), `{"name":"New"}`, 200, `{"name":"New"}`},
		{"guest", "GET", at(dbtest.One), "", 200, `{"name":"New"}`},
	} {
		r := httptest.NewRequest(c.method, c.path, strings.NewReader(c.body))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Cookie", cookieName+"="+c.who)
		if a := send(s, r); a.Code != c.status || !strings.Contains(a.Body.String(), c.answer) {
			t.Errorf("%s: %s %s %s: want %d %s, got %d %s", c.who, c.method, c.path, c.body, c.status, c.answer, a.Code, a.Body)
		}
	}
	if !strings.Contains(log.String(), "endpoint_db_test.go") || !strings.Contains(log.String(), `"cause":"http.noEvent"`) {
		t.Errorf("the log does not say which endpoint is broken, and why: %s", log)
	}
	if strings.Count(log.String(), "the database refused a text") != 2 {
		t.Errorf("a refused text can be a mistake of ours, so it belongs in the log, and nothing else does under this name: %s", log)
	}
	made, err := json.Marshal(s.api.OpenAPI().Paths[inWorkspace+"/trial/list"])
	if text := string(made); err != nil || !strings.Contains(text, `"security":[{"cookie":[]},{"token":["read"]}]`) || !strings.Contains(text, `"name":"workspace_id"`) || !strings.Contains(text, `"format":"uuid"`) {
		t.Errorf("the description of an endpoint in a workspace: %s %v", text, err)
	}
}

// The permission is asked in the one transaction of the change, so nobody can lose it in between.
func TestPermissionInTheSameTransaction(t *testing.T) {
	d, admin := dbtest.Open(t, "same")
	dbtest.Fill(t, admin)
	s := newServerWith(Parts{Log: slog.New(slog.DiscardHandler), Session: func(context.Context, string) (Session, error) { // no DB
		return Session{UserID: uuid.MustParse(dbtest.ID("member"))}, nil
	}})
	begun, ran := 0, false
	transaction := func(ctx context.Context, who db.Who, fn func(*db.Tx) error) error {
		begun++
		return d.Change(ctx, who, fn)
	}
	workspaceEndpoint(s, "DELETE", "/trial", access.WorkspaceManage, transaction, func(context.Context, *db.Tx, *struct{}) (*struct{}, error) { ran = true; return nil, nil })
	r := httptest.NewRequest("DELETE", "/api/v1/workspaces/"+dbtest.One+"/trial", nil)
	r.Header.Set("Cookie", cookieName+"=x")
	if a := send(s, r); a.Code != 403 || begun != 1 || ran {
		t.Errorf("%d, %d transactions, the change ran: %v", a.Code, begun, ran)
	}
}

// A client that hangs up during a statement is no fault of ours, and a database that has gone away is "busy".
func TestLeaving(t *testing.T) {
	_, admin := dbtest.Open(t, "leaving")
	dbtest.Fill(t, admin)
	address, err := url.Parse(admin)
	if err != nil {
		t.Fatal(err)
	}
	between, cut := forward(t, address.Host)
	d, err := db.Open(t.Context(), "postgres://"+between+"/leaving?sslmode=disable", dbtest.Key)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(d.Close)
	log := &lines{}
	s := newServerWith(Parts{Log: slog.New(slog.NewJSONHandler(log, nil)), DB: d, Session: func(context.Context, string) (Session, error) {
		return Session{UserID: uuid.MustParse(dbtest.ID("owner"))}, nil
	}})
	read(s, "/sleep", access.WorkspaceRead, func(ctx context.Context, tx *db.Tx, _ *struct{}) (*struct{}, error) {
		_, err := tx.Exec(ctx, "select pg_sleep(20)")
		return nil, err
	})
	ctx, hangUp := context.WithCancel(t.Context())
	time.AfterFunc(200*time.Millisecond, hangUp)
	func() {
		defer func() {
			if thrown := recover(); thrown != http.ErrAbortHandler {
				t.Errorf("after hanging up: %v", thrown)
			}
		}()
		r := httptest.NewRequestWithContext(ctx, "GET", "/api/v1/workspaces/"+dbtest.One+"/sleep", nil)
		r.Header.Set("Cookie", cookieName+"=x")
		send(s, r)
	}()
	if strings.Contains(log.String(), `"level":"ERROR"`) {
		t.Errorf("after hanging up: %s", log)
	}
	cut()
	for _, path := range []string{"/.well-known/taskpro", "/api/v1/workspaces/" + dbtest.One + "/sleep"} {
		var status int
		for range 7 { // the first ones may get a connection that was open when the database went away
			r := httptest.NewRequest("GET", path, nil)
			r.Header.Set("Cookie", cookieName+"=x")
			status = send(s, r).Code
		}
		if status != 503 {
			t.Errorf("%s without a database: %d\n%s", path, status, log)
		}
	}
}

// forward passes connections on to an address until cut is called.
func forward(t *testing.T, to string) (address string, cut func()) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	var mutex sync.Mutex
	open := []io.Closer{listener}
	cut = func() {
		mutex.Lock()
		defer mutex.Unlock()
		for _, c := range open {
			_ = c.Close()
		}
	}
	t.Cleanup(cut)
	go func() {
		for {
			here, err := listener.Accept()
			if err != nil {
				return
			}
			there, err := net.Dial("tcp", to)
			if err != nil {
				_ = here.Close()
				continue
			}
			mutex.Lock()
			open = append(open, here, there)
			mutex.Unlock()
			go func() { _, _ = io.Copy(here, there) }()
			go func() { _, _ = io.Copy(there, here) }()
		}
	}()
	return listener.Addr().String(), cut
}

func TestAbout(t *testing.T) {
	d, admin := dbtest.Open(t, "about")
	s := newServerWith(Parts{Log: slog.New(slog.DiscardHandler), DB: d, Version: "1.2.3", MaxFile: 5})
	conn := dbtest.Connect(t, admin)
	for _, c := range []struct{ sql, want string }{
		{"select 1", `{"name":"Taskpro","version":"1.2.3","oldest_app":"1.0.0","sign_in":["password"],"providers":[],"max_file_bytes":5,"min_password_length":15}`}, // before the set-up
		{"insert into auth.instance_settings (name, password_sign_in, min_password_length) values ('Example', false, 12)", `{"name":"Example","version":"1.2.3","oldest_app":"1.0.0","sign_in":[],"providers":[],"max_file_bytes":5,"min_password_length":12}`},
	} {
		if _, err := conn.Exec(t.Context(), c.sql); err != nil {
			t.Fatal(err)
		}
		if a := get(s, "/.well-known/taskpro"); a.Code != 200 || strings.TrimSpace(a.Body.String()) != c.want || a.Header().Get("Content-Type") != "application/json" {
			t.Errorf("want %s, got %d %s", c.want, a.Code, a.Body)
		}
	}
}

var update = flag.Bool("update", false, "write the description of the API again")

const description = "../../../api/openapi.json"

func TestDescription(t *testing.T) {
	s, _ := newServer()
	made, err := json.MarshalIndent(s.api.OpenAPI(), "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	made = append(made, '\n')
	if *update {
		if err := os.WriteFile(description, made, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if committed, err := os.ReadFile(description); err != nil || string(committed) != string(made) {
		t.Errorf("%s is not what the endpoints are. Nobody edits it; run: go run ./tools/dev gen (%v)", description, err)
	}
}
