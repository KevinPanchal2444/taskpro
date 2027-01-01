package db_test

import (
	"context"
	"database/sql"
	"encoding/binary"
	"errors"
	"fmt"
	"maps"
	"net"
	"net/url"
	"os/exec"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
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

// quiet waits until all connections are cleaned and given back.
func quiet(t *testing.T, pool *pgxpool.Pool) *pgxpool.Pool {
	t.Helper()
	for end := time.Now().Add(5 * time.Second); pool.Stat().AcquiredConns() > 0; time.Sleep(time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("a connection was not given back")
		}
	}
	return pool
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
	pid := query[int](t, quiet(t, app), pidSQL)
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
		"cancelled before the commit": func(_ context.Context, cancel func(), _ *db.Tx) error { cancel(); return nil },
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
				quiet(t, app)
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
				if got := query[string](t, quiet(t, app), whoSQL); got != "/" {
					t.Errorf("%s: afterwards the connection still has %q", kind, got)
				}
				if got := query[int](t, quiet(t, app), pidSQL); got != pid {
					t.Errorf("%s: the connection was lost", kind)
				}
			}
		})
	}
}

// No query should do any of this. If one does, the next person must not notice.
func TestNothingIsLeftBehind(t *testing.T) {
	d, _ := open(t, "left_behind")
	app := d.Pools()[0]
	pid := query[int](t, quiet(t, app), pidSQL)
	const state = whoSQL + " || (select ' ' || count(*) from pg_cursors where is_holdable) || (select ' ' || count(*) from pg_locks where locktype = 'advisory')" +
		" || ' ' || current_setting('statement_timeout') || ' ' || current_setting('default_transaction_read_only')"
	clean := query[string](t, quiet(t, app), state)
	for _, sql := range []string{
		"select set_config('app.user_id', '" + id("owner") + "', false)",
		"commit; select set_config('app.workspace_id', '" + two + "', false)",
		"declare c cursor with hold for select 'planted'",
		"select pg_advisory_lock(1)",
		"set statement_timeout = 0",
		"set default_transaction_read_only = on",
	} {
		quiet(t, app)
		_ = d.Change(t.Context(), ann, func(tx *db.Tx) error { _, err := tx.Exec(t.Context(), sql); return err })
		if got := query[string](t, quiet(t, app), state); got != clean {
			t.Errorf("after %q the next one finds %q, not %q", sql, got, clean)
		}
		if got := query[int](t, quiet(t, app), pidSQL); got != pid {
			t.Errorf("after %q the connection was lost", sql)
		}
	}
	if err := d.Change(t.Context(), ann, func(tx *db.Tx) error {
		_, err := tx.Exec(t.Context(), "create temporary table workspaces as select 'planted' as name")
		return err
	}); err == nil || !strings.Contains(err.Error(), "permission denied") {
		t.Errorf("a temporary table: %v", err)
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
		"taskpro_app, repeatable read, read only on": person(d.Read),
		"taskpro_app, read committed, read only off": person(d.Change),
		"taskpro_app, read committed, read only on": func(ctx context.Context, fn func(*db.Tx) error) error { // an API token that only reads
			return d.Change(ctx, db.Who{User: ann.User, Workspace: ann.Workspace, OnlyReads: true}, fn)
		},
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
	for i, want := range []string{"16 5s 15s 30s", "6 5s 15s 30s", "10 5s 10min 1min"} {
		pool := d.Pools()[i]
		if got := fmt.Sprint(pool.Config().MaxConns, " ", query[string](t, pool, "select concat_ws(' ', current_setting('lock_timeout'), current_setting('statement_timeout'), current_setting('idle_in_transaction_session_timeout'))")); got != want {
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

	// Two changes that wait for each other. PostgreSQL ends one of them.
	var pair errgroup.Group
	var first sync.WaitGroup
	first.Add(2)
	for i := range 2 {
		pair.Go(func() error {
			return d.Change(ctx, ann, func(tx *db.Tx) error {
				_, err := tx.Exec(ctx, "select pg_advisory_xact_lock($1)", 10+i)
				first.Done()
				first.Wait()
				if err == nil {
					_, err = tx.Exec(ctx, "select pg_advisory_xact_lock($1)", 11-i)
				}
				return err
			})
		})
	}
	if err := pair.Wait(); !errors.Is(err, db.ErrBusy) || !strings.Contains(err.Error(), "40P01") {
		t.Errorf("a deadlock: %v", err)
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

	// Ten jobs are normal, and say nothing against the database.
	free = make(chan struct{})
	for range 10 {
		group.Go(func() error { return d.Work(ctx, func(*db.Tx) error { taken <- struct{}{}; <-free; return nil }) })
	}
	for range 10 {
		<-taken
	}
	if err := d.CheckVersion(ctx); err != nil {
		t.Errorf("while ten jobs run: %v", err)
	}
	close(free)
	if err := group.Wait(); err != nil {
		t.Error(err)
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
	refused("a certificate that is not there", "postgres://127.0.0.1/taskpro?sslmode=verify-full&sslrootcert=/nowhere/ca.crt", secretKey, "names a file that cannot be read: open /nowhere/ca.crt")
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
		if step.name == "newer" {
			if err := db.Migrate(ctx, withRole(t, admin, "taskpro_owner", "test"), db.Migrations()); err == nil || !strings.Contains(err.Error(), step.want) {
				t.Errorf("an old migrate on a newer database: %v", err)
			}
		}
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
	// The first one makes the table of the versions, which would let the others in one after another.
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

// The files that Migrate refuses change nothing, and it goes on where goose, which did this in older versions, has stopped.
func TestMigrateAfterGoose(t *testing.T) {
	admin := dbtest.New(t, "after_goose_other", db.Migrations())
	if _, err := dbtest.Connect(t, admin).Exec(t.Context(), "create database after_goose owner taskpro_owner"); err != nil {
		t.Fatal(err)
	}
	owner := strings.Replace(withRole(t, admin, "taskpro_owner", "test"), "/after_goose_other?", "/after_goose?", 1)
	first := fstest.MapFS{"0001_first.sql": {Data: []byte("-- +goose Up\ncreate table a (id int primary key, other int references a deferrable initially deferred);\n")}}
	pool, err := sql.Open("pgx", owner)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	provider, err := goose.NewProvider(goose.DialectPostgres, pool, first)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := provider.Up(t.Context()); err != nil {
		t.Fatal(err)
	}
	conn := dbtest.Connect(t, owner)
	const rows = "insert into a values (1, 2), (2, 1);\n"
	for _, test := range []struct {
		files map[string]string
		want  string // empty: it succeeds
	}{
		{map[string]string{"0002_alone.sql": "-- +goose NO TRANSACTION\n-- +goose Up\n"}, `0002_alone.sql asks for "NO TRANSACTION"`},
		{map[string]string{"0002_back.sql": "-- +goose Up\n" + rows + "-- +goose Down\ndelete from a;"}, `0002_back.sql asks for "Down"`},
		{map[string]string{"0002_ends.sql": "-- +goose Up\n" + rows + "  COMMIT ;\nselect 1;"}, `0002_ends.sql has the line "COMMIT ;"`},
		{map[string]string{"0002_gone.sql": "-- +goose Up\n" + rows + "rollback;\r\n"}, `0002_gone.sql has the line "rollback;"`},
		{map[string]string{"0002_x.sql": "-- +goose Up\n" + rows, "0002_y.sql": "-- +goose Up\n"}, "0002_y.sql must have a higher number"},
		{map[string]string{"0002_rows.sql": "-- +goose Up\n" + rows, "0003_wrong.sql": "-- +goose Up\ninsert into a values (3, 4);"}, "0003_wrong.sql failed"},
		{map[string]string{"0002_rows.sql": "-- +goose Up\n" + rows, "0004_table.sql": "-- +goose Up\nalter table a add column more int;\ndo $$ begin\n  begin\n    null;\n  end;\nend $$;"}, ""},
		{map[string]string{"0002_rows.sql": "", "0003_late.sql": "-- +goose Up\n", "0004_table.sql": ""}, "never got the migration 0003_late.sql"},
	} {
		files := maps.Clone(first)
		for name, content := range test.files {
			files[name] = &fstest.MapFile{Data: []byte(content)}
		}
		if err := db.Migrate(t.Context(), owner, files); (err == nil) != (test.want == "") || err != nil && !strings.Contains(err.Error(), test.want) {
			t.Errorf("%q: %v", test.want, err)
		}
		want := "0,1"
		if test.want == "" || strings.Contains(test.want, "late") {
			want = "0,1,2,4"
		}
		if got := query[string](t, conn, "select string_agg(version_id::text, ',' order by id) from goose_db_version"); got != want {
			t.Errorf("%q: versions %s, not %s", test.want, got, want)
		}
	}
}

// PostgreSQL's log is read by more people than its passwords.
func TestLogOfPostgresHasNoPassword(t *testing.T) {
	_, admin := open(t, "in_the_log")
	if _, err := dbtest.Connect(t, admin).Exec(t.Context(), "alter database in_the_log set log_statement = 'all'"); err != nil {
		t.Fatal(err)
	}
	if err := db.SetPasswords(t.Context(), withRole(t, admin, "taskpro_owner", "test"), secretKey); err != nil {
		t.Fatal(err)
	}
	var log string
	for end := time.Now().Add(10 * time.Second); !strings.Contains(log, "alter role taskpro_worker password 'SCRAM-SHA-256$"); time.Sleep(50 * time.Millisecond) {
		if time.Now().After(end) { // Docker shows it a moment later
			t.Fatal("the log has no statement of SetPasswords")
		}
		out, err := exec.Command("docker", "logs", container(t, admin)).CombinedOutput()
		if err != nil {
			t.Fatal(err)
		}
		log = string(out)
	}
	if strings.Contains(log, workerPassword(t, secretKey)) {
		t.Error("the log has a password in it")
	}
}

// A role may change its own settings and password, and they last. The next migrate must repair it.
func TestMigrateRepairsTheRoles(t *testing.T) {
	d, admin := open(t, "repaired")
	if err := d.Change(t.Context(), ann, func(tx *db.Tx) error {
		_, err := tx.Exec(t.Context(), "alter role taskpro_app set default_transaction_read_only = on; alter role taskpro_app password 'other'")
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if err := db.SetPasswords(t.Context(), withRole(t, admin, "taskpro_owner", "test"), secretKey); err != nil {
		t.Fatal(err)
	}
	again, err := db.Open(t.Context(), withRole(t, admin, "", ""), secretKey)
	if err != nil {
		t.Fatal(err)
	}
	defer again.Close()
	if got := query[string](t, again.Pools()[0], "select current_setting('default_transaction_read_only')"); got != "off" {
		t.Error("the role can still not write")
	}
}

// A migration gives up when somebody holds the table, instead of blocking all who come after it.
func TestMigrationDoesNotBlock(t *testing.T) {
	migrations := fstest.MapFS{"0001_first.sql": {Data: []byte("-- +goose Up\ncreate table held ();\n")}}
	admin := dbtest.New(t, "held", migrations)
	holder, err := dbtest.Connect(t, admin).Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := holder.Exec(t.Context(), "select from held"); err != nil {
		t.Fatal(err)
	}
	migrations["0002_second.sql"] = &fstest.MapFile{Data: []byte("-- +goose Up\nalter table held add column more int;\n")}
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	if err := db.Migrate(ctx, withRole(t, admin, "taskpro_owner", "test"), migrations); err == nil || !strings.Contains(err.Error(), "lock timeout") {
		t.Errorf("%v", err)
	}
}

// PostgreSQL may be cleaning the database that has to go, and a killed run may have left a connection.
func TestDropWhileItIsInUse(t *testing.T) {
	admin := dbtest.New(t, "in_use", db.Migrations())
	conn := dbtest.Connect(t, admin)
	for _, sql := range []string{"alter system set autovacuum_naptime = '1s'", "select pg_reload_conf()", "create database in_use_trial owner taskpro_owner"} {
		if _, err := conn.Exec(t.Context(), sql); err != nil {
			t.Fatal(err)
		}
	}
	beside := dbtest.Connect(t, strings.Replace(withRole(t, admin, "taskpro_owner", "test"), "/in_use", "/in_use_trial", 1)) // stays open
	if _, err := beside.Exec(t.Context(), `create table much with (autovacuum_vacuum_cost_delay = 100, autovacuum_vacuum_cost_limit = 1) as
		select i, repeat('x', 500) from generate_series(1, 20000) i; delete from much`); err != nil {
		t.Fatal(err)
	}
	for cleaning, end := 0, time.Now().Add(time.Minute); cleaning == 0; time.Sleep(20 * time.Millisecond) {
		if err := conn.QueryRow(t.Context(), "select count(*) from pg_stat_activity where datname = 'in_use_trial' and backend_type = 'autovacuum worker'").Scan(&cleaning); err != nil {
			t.Fatal(err)
		}
		if time.Now().After(end) {
			t.Fatal("PostgreSQL does not clean")
		}
	}
	owner, err := db.OpenOwner(t.Context(), withRole(t, admin, "taskpro_owner", "test"), func() {})
	if err != nil {
		t.Fatal(err)
	}
	defer owner.Close()
	if err := owner.Drop(t.Context(), "in_use_trial"); err != nil {
		t.Error(err)
	}
}

// Whether another try helps: PostgreSQL is starting, or something accepts and never answers.
func TestNotThereYet(t *testing.T) {
	for name, answer := range map[string]string{"starting": "SFATAL\x00VFATAL\x00C57P03\x00Mthe database system is starting up\x00\x00", "silent": ""} {
		t.Run(name, func(t *testing.T) {
			listener, err := net.Listen("tcp", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			defer listener.Close()
			go func() {
				for {
					conn, err := listener.Accept()
					if err != nil {
						return
					}
					_, _ = conn.Read(make([]byte, 1000))
					if answer != "" {
						_, _ = conn.Write(append(binary.BigEndian.AppendUint32([]byte("E"), uint32(len(answer)+4)), answer...))
						conn.Close()
					}
				}
			}()
			start := time.Now()
			_, err = db.Open(t.Context(), "postgres://"+listener.Addr().String()+"/x?sslmode=disable", secretKey)
			if !errors.Is(err, db.ErrNotThere) || time.Since(start) > 4*time.Second {
				t.Errorf("%v after %v", err, time.Since(start))
			}
		})
	}
}

// After a restart of PostgreSQL the server's old connections are dead. Whoever gets one is told to try again.
func TestRestartOfPostgres(t *testing.T) {
	d, admin := open(t, "restarted")
	query[int](t, quiet(t, d.Pools()[0]), pidSQL)
	quiet(t, d.Pools()[0])
	if _, err := dbtest.Connect(t, admin).Exec(t.Context(), "select pg_terminate_backend(pid) from pg_stat_activity where datname = 'restarted' and usename = 'taskpro_app'"); err != nil {
		t.Fatal(err)
	}
	nothing := func(*db.Tx) error { return nil }
	if err := d.Read(t.Context(), ann, nothing); !errors.Is(err, db.ErrBusy) {
		t.Errorf("on a dead connection: %v", err)
	}
	if err := d.Read(t.Context(), ann, nothing); err != nil {
		t.Errorf("the next one: %v", err)
	}
}
