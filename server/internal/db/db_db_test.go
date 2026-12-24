package db_test

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/google/uuid"
	"golang.org/x/sync/errgroup"

	"github.com/KevinPanchal2444/taskpro/server/internal/db"
	"github.com/KevinPanchal2444/taskpro/server/internal/db/dbtest"
	"github.com/KevinPanchal2444/taskpro/server/internal/db/gen"
)

// The tests of this file do not run in parallel: they change the passwords of roles, which all databases share.

var (
	secretKey = []byte("0123456789abcdef0123456789abcdef")
	ann       = db.Who{User: uuid.MustParse(id("ann")), Workspace: uuid.MustParse(one)}
)

// open does what an installation does: migrate, set the passwords, connect as the server.
func open(t *testing.T, name string) (d *db.DB, admin string) {
	t.Helper()
	admin = dbtest.New(t, name, db.Migrations())
	if err := db.SetPasswords(t.Context(), withRole(t, admin, "taskpro_owner", "test"), secretKey); err != nil {
		t.Fatal(err)
	}
	d, err := db.Open(t.Context(), withRole(t, admin, "", ""), secretKey)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(d.Close)
	return d, admin
}

// withRole is the same address with another role, or with none.
func withRole(t *testing.T, address, role, password string) string {
	t.Helper()
	u, err := url.Parse(address)
	if err != nil {
		t.Fatal(err)
	}
	if u.User = nil; role != "" {
		u.User = url.UserPassword(role, password)
	}
	return u.String()
}

func query[T any](t *testing.T, tx gen.DBTX, sql string, args ...any) (value T) {
	t.Helper()
	if err := tx.QueryRow(context.WithoutCancel(t.Context()), sql, args...).Scan(&value); err != nil {
		t.Errorf("%s: %v", sql, err)
	}
	return value
}

const (
	whoSQL = "select coalesce(current_setting('app.user_id', true), '') || '/' || coalesce(current_setting('app.workspace_id', true), '')"
	pidSQL = "select pg_backend_pid()"
)

func TestNoPersonAfterTheRequest(t *testing.T) {
	d, _ := open(t, "person")
	app := d.Pools()[0]
	pid := query[int](t, app, pidSQL)
	fault := errors.New("a fault")
	for name, end := range map[string]func(ctx context.Context, cancel func(), tx *db.Tx) error{
		"commit":   func(context.Context, func(), *db.Tx) error { return nil },
		"rollback": func(context.Context, func(), *db.Tx) error { return fault },
		"panic":    func(context.Context, func(), *db.Tx) error { panic(fault) },
		"wrong SQL": func(ctx context.Context, _ func(), tx *db.Tx) error {
			_, err := tx.Exec(ctx, "select 1/0")
			return err
		},
		"fault that nobody looked at": func(ctx context.Context, _ func(), tx *db.Tx) error {
			_, _ = tx.Exec(ctx, "select 1/0")
			return nil
		},
		"cancelled in a query": func(ctx context.Context, cancel func(), tx *db.Tx) error {
			time.AfterFunc(50*time.Millisecond, cancel)
			_, err := tx.Exec(ctx, "select pg_sleep(20)")
			return err
		},
		"cancelled between queries": func(ctx context.Context, cancel func(), tx *db.Tx) error {
			cancel()
			_, err := tx.Exec(ctx, "select 1")
			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			for kind, run := range map[string]func(context.Context, db.Who, func(*db.Tx) error) error{"read": d.Read, "change": d.Change} {
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				start := time.Now()
				err := func() (err error) {
					defer func() {
						if recover() != nil {
							err = fault
						}
					}()
					return run(ctx, ann, func(tx *db.Tx) error {
						if got := query[string](t, tx, whoSQL); got != ann.User.String()+"/"+one {
							t.Errorf("%s: inside it is %q", kind, got)
						}
						return end(ctx, cancel, tx)
					})
				}()
				if (err == nil) != (name == "commit") || errors.Is(err, db.ErrBusy) || time.Since(start) > time.Second {
					t.Errorf("%s: %v after %v", kind, err, time.Since(start))
				}
				if got := query[string](t, app, whoSQL); got != "/" {
					t.Errorf("%s: afterwards the connection still has %q", kind, got)
				}
				if got := query[int](t, app, pidSQL); got != pid {
					t.Errorf("%s: the connection was lost", kind)
				}
			}
		})
	}
}

// A late cancellation must not hit the next request on the same connection.
func TestManyCancelledRequests(t *testing.T) {
	d, _ := open(t, "cancelled")
	var group errgroup.Group
	for worker := range 8 {
		group.Go(func() error {
			for i := range 20 {
				ctx, cancel := context.WithTimeout(t.Context(), time.Duration(worker+i)*300*time.Microsecond)
				_ = d.Change(ctx, ann, func(tx *db.Tx) error { _, err := tx.Exec(ctx, "select pg_sleep(0.005)"); return err })
				cancel()
				if err := d.Read(t.Context(), ann, func(tx *db.Tx) error { _, err := tx.Exec(t.Context(), "select 1"); return err }); err != nil {
					return err
				}
			}
			return nil
		})
	}
	if err := group.Wait(); err != nil {
		t.Error(err)
	}
}

func TestTransactions(t *testing.T) {
	d, _ := open(t, "transactions")
	ctx := t.Context()
	const about = "select session_user || ', ' || current_setting('transaction_isolation') || ', read only ' || current_setting('transaction_read_only')"
	person := func(run func(context.Context, db.Who, func(*db.Tx) error) error) func(context.Context, func(*db.Tx) error) error {
		return func(ctx context.Context, fn func(*db.Tx) error) error { return run(ctx, ann, fn) }
	}
	for want, run := range map[string]func(context.Context, func(*db.Tx) error) error{
		"taskpro_app, repeatable read, read only on":    person(d.Read),
		"taskpro_app, read committed, read only off":    person(d.Change),
		"taskpro_auth, read committed, read only off":   d.Auth,
		"taskpro_worker, read committed, read only off": d.Work,
	} {
		if err := run(ctx, func(tx *db.Tx) error {
			if got := query[string](t, tx, about); got != want {
				t.Errorf("got %q, want %q", got, want)
			}
			return nil
		}); err != nil {
			t.Error(err)
		}
	}
	called := false
	if err := d.Change(ctx, db.Who{Workspace: ann.Workspace}, func(*db.Tx) error { called = true; return nil }); err == nil || called {
		t.Error("a transaction without a person began")
	}
	const add = "insert into auth.users (email, name) values ($1, 'Ann')"
	_ = d.Auth(ctx, func(tx *db.Tx) error { _, _ = tx.Exec(ctx, add, "no@example.com"); return errors.New("a fault") })
	if err := d.Auth(ctx, func(tx *db.Tx) error { _, err := tx.Exec(ctx, add, "yes@example.com"); return err }); err != nil {
		t.Error(err)
	}
	if got := query[string](t, d.Pools()[1], "select string_agg(email, ',') from auth.users"); got != "yes@example.com" {
		t.Errorf("stored: %q", got)
	}
}

func TestBusy(t *testing.T) {
	d, _ := open(t, "busy")
	ctx := t.Context()
	for i, want := range []string{"16 5s 15s", "6 5s 15s", "10 5s 10min"} {
		pool := d.Pools()[i]
		if got := fmt.Sprint(pool.Config().MaxConns, " ", query[string](t, pool, "select current_setting('lock_timeout') || ' ' || current_setting('statement_timeout')")); got != want {
			t.Errorf("pool %d: %s, want %s", i, got, want)
		}
	}

	const lock = "select pg_advisory_xact_lock(1)"
	err := d.Change(ctx, ann, func(tx *db.Tx) error {
		if _, err := tx.Exec(ctx, lock); err != nil {
			return err
		}
		if err := d.Change(ctx, ann, func(tx *db.Tx) error {
			_, err := tx.Exec(ctx, "set local lock_timeout = '100ms'; "+lock)
			return err
		}); !errors.Is(err, db.ErrBusy) {
			t.Errorf("waiting for a lock: %v", err)
		}
		_, err := tx.Exec(ctx, "set local statement_timeout = '100ms'; select pg_sleep(20)")
		return err
	})
	if !errors.Is(err, db.ErrBusy) {
		t.Errorf("a slow statement: %v", err)
	}

	// All 16 connections for requests are taken.
	var group errgroup.Group
	taken, free := make(chan struct{}), make(chan struct{})
	for range 16 {
		group.Go(func() error {
			return d.Change(ctx, ann, func(*db.Tx) error { taken <- struct{}{}; <-free; return nil })
		})
	}
	for range 16 {
		<-taken
	}
	nothing := func(*db.Tx) error { return nil }
	start := time.Now()
	err = d.Read(ctx, ann, nothing)
	if took := time.Since(start); !errors.Is(err, db.ErrBusy) || took < 1900*time.Millisecond || took > 2500*time.Millisecond {
		t.Errorf("no free connection: %v after %v", err, took)
	}
	short, cancel := context.WithTimeout(ctx, 50*time.Millisecond)
	defer cancel()
	if err := d.Read(short, ann, nothing); err == nil || errors.Is(err, db.ErrBusy) {
		t.Errorf("a person who left while waiting: %v", err)
	}
	if err := d.Auth(ctx, nothing); err != nil {
		t.Errorf("signing in must still work: %v", err)
	}
	close(free)
	if err := group.Wait(); err != nil {
		t.Error(err)
	}
	if err := d.Read(ctx, ann, nothing); err != nil {
		t.Errorf("afterwards: %v", err)
	}
}

func TestStartIsRefused(t *testing.T) {
	d, admin := open(t, "refused")
	ctx := t.Context()
	address := withRole(t, admin, "", "")
	refused := func(name, address string, key []byte, want string) {
		t.Helper()
		started, err := db.Open(ctx, address, key)
		if err == nil {
			started.Close()
			t.Errorf("%s: it started", name)
		} else if !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %q does not say %q", name, err, want)
		}
	}
	const owner = "must not contain a name or password"
	refused("owner", withRole(t, admin, "taskpro_owner", "test"), secretKey, owner)
	refused("owner in the query", address+"&user=taskpro_owner&password=test", secretKey, owner)
	refused("other form", "host=127.0.0.1 user=taskpro_owner password=test", secretKey, "expected something like")
	refused("other secret key", address, []byte("another key with 32 bytes, wrong"), "same TASKPRO_SECRET_KEY")
	refused("short secret key", address, secretKey[:31], "32 bytes")

	conn := dbtest.Connect(t, admin)
	for _, step := range []struct{ name, sql, want string }{
		{"newer", "insert into goose_db_version (version_id, is_applied) values (9999, true)", "start the newer Taskpro"},
		{"older", "delete from goose_db_version where version_id > 0", "run `taskpro migrate`"},
		{"never migrated", "drop table goose_db_version", "run `taskpro migrate`"},
	} {
		if err := d.CheckVersion(ctx); (err != nil) != (step.name != "newer") {
			t.Errorf("before %q the running server says %v", step.name, err)
		}
		if _, err := conn.Exec(ctx, step.sql); err != nil {
			t.Fatal(err)
		}
		refused(step.name, address, secretKey, step.want)
	}
}

func TestErrorsHaveNoPassword(t *testing.T) {
	_, admin := open(t, "passwords")
	u, err := url.Parse(admin)
	if err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	for name, address := range map[string]string{
		"wrong password":   "postgres://taskpro_owner:hunter2@" + u.Host + "/passwords",
		"nobody listens":   "postgres://taskpro_owner:hunter2@127.0.0.1:1/passwords",
		"slash":            "postgres://taskpro_owner:hunter2/x@" + u.Host + "/passwords",
		"percent":          "postgres://taskpro_owner:%hunter2@" + u.Host + "/passwords",
		"port":             "postgres://taskpro_owner:hunter2@" + u.Hostname() + ":hunter2/passwords",
		"unknown database": "postgres://taskpro_owner:hunter2@" + u.Host + "/hunter",
	} {
		_, open := db.Open(ctx, address, secretKey)
		for what, err := range map[string]error{"open": open, "migrate": db.Migrate(ctx, address, db.Migrations()), "passwords": db.SetPasswords(ctx, address, secretKey)} {
			if err == nil || strings.Contains(fmt.Sprintf("%v %+v", err, err), "unter2") {
				t.Errorf("%s, %s: %v", name, what, err)
			}
		}
	}
	// The server's own passwords: one that PostgreSQL refuses, and one for a server that is not there.
	other := []byte("another key with 32 bytes, wrong")
	for _, address := range []string{withRole(t, admin, "", ""), "postgres://127.0.0.1:1/passwords"} {
		_, err := db.Open(ctx, address, other)
		if err == nil || !strings.Contains(err.Error(), "taskpro_worker") || strings.Contains(err.Error(), workerPassword(t, other)) {
			t.Errorf("%v", err)
		}
	}
}

func TestTwoMigrateAtOnce(t *testing.T) {
	admin := dbtest.New(t, "first", db.Migrations())
	if _, err := dbtest.Connect(t, admin).Exec(t.Context(), "create database at_once owner taskpro_owner"); err != nil {
		t.Fatal(err)
	}
	owner := strings.Replace(withRole(t, admin, "taskpro_owner", "test"), "/first?", "/at_once?", 1)
	// The first one makes goose's own table, which would let the others in one after another.
	migrations := fstest.MapFS{"0001_first.sql": {Data: []byte("-- +goose Up\nselect 1;\n")}}
	if err := db.Migrate(t.Context(), owner, migrations); err != nil {
		t.Fatal(err)
	}
	migrations["0002_slow.sql"] = &fstest.MapFile{Data: []byte("-- +goose Up\nselect pg_sleep(0.5);\ncreate table once ();\n")}
	var group errgroup.Group
	for range 4 {
		group.Go(func() error {
			if err := db.Migrate(t.Context(), owner, migrations); err != nil {
				return err
			}
			return db.SetPasswords(t.Context(), owner, secretKey)
		})
	}
	if err := group.Wait(); err != nil {
		t.Error(err)
	}
	for range 8 {
		group.Go(func() error {
			for range 5 {
				if err := db.SetPasswords(t.Context(), owner, secretKey); err != nil {
					return err
				}
			}
			return nil
		})
	}
	if err := group.Wait(); err != nil {
		t.Error("passwords:", err)
	}
}
