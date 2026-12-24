package http

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"log/slog"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/KevinPanchal2444/taskpro/server/internal/access"
	"github.com/KevinPanchal2444/taskpro/server/internal/db"
	"github.com/KevinPanchal2444/taskpro/server/internal/db/dbtest"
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
		return Session{User: uuid.MustParse(dbtest.ID(token))}, nil
	}})
	broken := errors.New("broken")
	rename := func(after error) func(context.Context, *db.Tx, *name) (*name, error) {
		return func(ctx context.Context, tx *db.Tx, in *name) (*name, error) {
			if _, err := tx.Exec(ctx, "update workspaces set name = $1 where id = app.workspace_id()", in.Body.Name); err != nil {
				return nil, err
			}
			return in, after
		}
	}
	change(s, "PATCH", "", access.WorkspaceManage, rename(nil))
	change(s, "PUT", "", access.WorkspaceManage, rename(broken))
	change(s, "POST", "/busy", access.WorkspaceManage, rename(db.ErrBusy))
	change(s, "POST", "/away", access.WorkspaceManage, rename(db.ErrNotThere))
	read(s, "", access.WorkspaceRead, func(ctx context.Context, tx *db.Tx, _ *struct{}) (*name, error) {
		var out name
		return &out, tx.QueryRow(ctx, "select name from workspaces where id = app.workspace_id()").Scan(&out.Body.Name)
	})
	read(s, "/write", access.WorkspaceRead, func(ctx context.Context, tx *db.Tx, _ *struct{}) (*struct{}, error) {
		_, err := tx.Exec(ctx, "update workspaces set name = 'Never' where id = app.workspace_id()")
		return nil, err
	})
	at := func(workspace string) string { return "/api/v1/workspaces/" + workspace }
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
		{"owner", "GET", at(dbtest.One), "", 200, `{"name":"One"}`},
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
	if !strings.Contains(log.String(), "endpoint_db_test.go") {
		t.Errorf("the log does not say which endpoint is broken: %s", log)
	}
}

func TestAbout(t *testing.T) {
	d, admin := dbtest.Open(t, "about")
	s := newServerWith(Parts{Log: slog.New(slog.DiscardHandler), DB: d, Version: "1.2.3"})
	conn := dbtest.Connect(t, admin)
	for _, c := range []struct{ sql, want string }{
		{"select 1", `{"name":"Taskpro","version":"1.2.3","oldest_app":"1.0.0","sign_in":["password"]}`}, // before the set-up
		{"insert into auth.instance_settings (name, password_sign_in) values ('Example', false)", `{"name":"Example","version":"1.2.3","oldest_app":"1.0.0","sign_in":[]}`},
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
