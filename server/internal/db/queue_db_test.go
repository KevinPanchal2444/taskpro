package db_test

import (
	"context"
	"errors"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"
	"github.com/riverqueue/river/rivermigrate"

	"github.com/KevinPanchal2444/taskpro/server/internal/db"
	"github.com/KevinPanchal2444/taskpro/server/internal/db/dbtest"
)

// Our migrations write River's tables out. A new version of River that needs others fails here.
func TestTablesOfRiver(t *testing.T) {
	ours := dbtest.New(t, "river_ours", db.Migrations())
	if _, err := dbtest.Connect(t, ours).Exec(t.Context(), "create database river_theirs"); err != nil {
		t.Fatal(err)
	}
	theirs := strings.Replace(ours, "/river_ours?", "/river_theirs?", 1)
	pool, err := pgxpool.New(t.Context(), theirs)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	if _, err := pool.Exec(t.Context(), "create schema river"); err != nil {
		t.Fatal(err)
	}
	migrator, err := rivermigrate.New(riverpgxv5.New(pool), &rivermigrate.Config{Schema: "river"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := migrator.Migrate(t.Context(), rivermigrate.DirectionUp, nil); err != nil {
		t.Fatal(err)
	}
	// Some of its migrations change only data and leave no trace in the tables.
	all := migrator.AllVersions()
	if newest := all[len(all)-1].Version; newest != 8 {
		t.Errorf("River has migration %d, 0002_river.sql ends with 8: write a new migration", newest)
	}
	tables := func(address string) string {
		u, err := url.Parse(address)
		if err != nil {
			t.Fatal(err)
		}
		// Without its list of migrations, which only its own tool uses.
		return versionLines.ReplaceAllString(run(t, "docker", "exec", container(t, address), "pg_dump", "-U", "postgres", "--schema-only", "--restrict-key=schema",
			"--no-owner", "--no-privileges", "--schema=river", "--exclude-table=river.river_migration", strings.TrimPrefix(u.Path, "/")), "")
	}
	want, got := strings.Split(tables(theirs), "\n"), strings.Split(tables(ours), "\n")
	if len(want) < 100 {
		t.Errorf("River made only %d lines", len(want))
	}
	for i := range max(len(want), len(got)) {
		if i >= len(want) || i >= len(got) || want[i] != got[i] {
			t.Fatalf("line %d differs\nRiver: %q\nours:  %q", i+1, want[min(i, len(want)-1)], got[min(i, len(got)-1)])
		}
	}
}

type testJob struct {
	Number int `json:"number"`
}

func (testJob) Kind() string  { return "test_job" }
func (testJob) Queue() string { return "slow" }
func (testJob) Priority() int { return 3 }

func TestQueue(t *testing.T) {
	d, admin := open(t, "queued")
	ctx, conn := t.Context(), dbtest.Connect(t, admin)
	back := errors.New("taken back")
	for name, in := range map[string]func(func(*db.Tx) error) error{
		"app":    func(fn func(*db.Tx) error) error { return d.Change(ctx, ann, fn) },
		"auth":   func(fn func(*db.Tx) error) error { return d.Auth(ctx, fn) },
		"worker": func(fn func(*db.Tx) error) error { return d.Work(ctx, fn) },
	} {
		if err := in(func(tx *db.Tx) error { return errors.Join(tx.Queue(ctx, testJob{1}), back) }); !errors.Is(err, back) || strings.Contains(err.Error(), "SQLSTATE") {
			t.Errorf("%s: %v", name, err)
		}
		if err := in(func(tx *db.Tx) error { return tx.Queue(ctx, testJob{2}) }); err != nil {
			t.Errorf("%s: %v", name, err)
		}
		const jobs = "select coalesce(string_agg(concat_ws(' ', kind, queue, priority, state, args), ', '), 'none') from river.river_job"
		if got := query[string](t, conn, jobs); got != `test_job slow 3 available {"number": 2}` {
			t.Errorf("%s: queued: %s", name, got)
		}
		if _, err := conn.Exec(ctx, "delete from river.river_job"); err != nil {
			t.Fatal(err)
		}
	}
	if err := d.Read(ctx, ann, func(tx *db.Tx) error { return tx.Queue(ctx, testJob{}) }); err == nil {
		t.Error("a transaction that only reads queued a job")
	}
}

// Working on jobs is tried in the package jobs, as taskpro_worker.
func TestRightsToTheQueue(t *testing.T) {
	d, admin := open(t, "queue_rights")
	conn := dbtest.Connect(t, admin)
	got := query[string](t, conn, `select string_agg(line, E'\n' order by line) from (
		select r || ' ' || c.relname || ': ' || string_agg(p, ' ' order by p) as line
		from unnest(array['taskpro_app', 'taskpro_auth', 'taskpro_worker']) r, pg_class c,
			unnest(array['select', 'insert', 'update', 'delete', 'truncate', 'trigger', 'references', 'maintain']) p
		where c.relnamespace = 'river'::regnamespace and c.relkind = 'r' and has_table_privilege(r, c.oid, p) group by r, c.relname)`)
	want := strings.Join([]string{"taskpro_app river_job: select", "taskpro_auth river_job: select",
		"taskpro_worker river_job: delete insert maintain select update", "taskpro_worker river_leader: delete insert select update", "taskpro_worker river_queue: delete insert select update"}, "\n")
	if got != want {
		t.Errorf("rights to tables:\n%s\nwant:\n%s", got, want)
	}
	for right, want := range map[string]string{
		"update": "kind",
		"insert": "args created_at id kind max_attempts metadata priority queue scheduled_at state tags unique_key unique_states", // without attempted_at
	} {
		for _, role := range []string{"taskpro_app", "taskpro_auth"} {
			if got := query[string](t, conn, `select string_agg(attname, ' ' order by attname) from pg_attribute where attrelid = 'river.river_job'::regclass
				and attnum > 0 and has_column_privilege('`+role+`', attrelid, attnum, '`+right+`')`); got != want {
				t.Errorf("%s may %s the columns %s, want %s", role, right, got, want)
			}
		}
	}
	if _, err := conn.Exec(t.Context(), "set role taskpro_owner; create table river.later (); reset role"); err != nil {
		t.Fatal(err)
	}
	if query[bool](t, conn, "select has_table_privilege('taskpro_app', 'river.later', 'select') or has_table_privilege('taskpro_worker', 'river.later', 'select')") {
		t.Error("a later table of River is open to the server's roles without anybody deciding it")
	}

	// River does this every night.
	names := river.ReindexerIndexNamesDefault()
	if !slices.Contains(names, "river_job_pkey") {
		t.Error(names)
	}
	for _, name := range names {
		if _, err := d.Pools()[2].Exec(context.Background(), "reindex index concurrently river."+name); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}
