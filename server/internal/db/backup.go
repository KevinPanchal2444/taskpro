package db

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/KevinPanchal2444/taskpro/server/internal/db/gen"
)

// Owner works on whole databases, with the rights of the owner of the tables. Only migrate, backup and restore use it.
type Owner struct {
	// Major is the major version of PostgreSQL.
	Major int

	conn *pgx.Conn // to the database postgres, because nobody can be inside a database that gets another name
	url  *url.URL
	name string
}

// OpenOwner connects. Only one Owner of a database can be open, so that nobody migrates during a backup or removes
// what another one is writing. A second one calls waiting and waits.
func OpenOwner(ctx context.Context, address string, waiting func()) (*Owner, error) {
	u, err := url.Parse(address)
	if err != nil {
		return nil, errAddress
	}
	o := &Owner{url: u, name: strings.TrimPrefix(u.Path, "/")}
	if o.conn, err = connect(ctx, o.Address("postgres")); err != nil {
		return nil, err
	}
	const lock = "(hashtextextended('taskpro owner ' || $1, 0))"
	var got bool
	err = o.conn.QueryRow(ctx, "select current_setting('server_version_num')::int / 10000, pg_try_advisory_lock"+lock, o.name).Scan(&o.Major, &got)
	if err == nil && !got {
		waiting()
		_, err = o.conn.Exec(ctx, "select pg_advisory_lock"+lock, o.name)
	}
	if err != nil {
		o.Close()
		return nil, err
	}
	return o, nil
}

// Close lets the next one in.
func (o *Owner) Close() {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	_ = o.conn.Close(ctx)
}

// Name is the name of the installation's database.
func (o *Owner) Name() string { return o.name }

// Address is the address of a database on the same server. It contains the owner's password.
func (o *Owner) Address(database string) string {
	u := *o.url
	u.Path = "/" + database
	return u.String()
}

func connect(ctx context.Context, address string) (*pgx.Conn, error) {
	config, err := pgx.ParseConfig(address)
	if err != nil {
		return nil, addressFault(err)
	}
	return pgx.ConnectConfig(ctx, config)
}

// Inside runs fn in a transaction in a database, as the owner.
func (o *Owner) Inside(ctx context.Context, database string, fn func(*gen.Queries) error) error {
	return o.inside(ctx, database, pgx.TxOptions{}, func(tx pgx.Tx) error { return fn(gen.New(tx)) })
}

func (o *Owner) inside(ctx context.Context, database string, options pgx.TxOptions, fn func(pgx.Tx) error) error {
	conn, err := connect(ctx, o.Address(database))
	if err != nil {
		return err
	}
	defer conn.Close(context.WithoutCancel(ctx))
	return pgx.BeginTxFunc(ctx, conn, options, fn)
}

// Moment is what a database contains at one moment.
type Moment struct {
	ID      string           // pg_dump sees the same moment with it, as long as the function of Look runs
	Version int64            // see Owner.Version
	Rows    map[string]int64 // of each table
	Files   []gen.StoredFilesRow
}

// Look shows fn one moment of a database.
func (o *Owner) Look(ctx context.Context, database string, fn func(Moment) error) error {
	return o.inside(ctx, database, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		m := Moment{Rows: map[string]int64{}}
		rows, err := tx.Query(ctx, `select format('%I.%I', n.nspname, c.relname) from pg_class c join pg_namespace n on n.oid = c.relnamespace
			where c.relkind = 'r' and n.nspname <> 'information_schema' and n.nspname !~ '^pg_' order by 1`)
		if err != nil {
			return err
		}
		tables, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			return err
		}
		for _, table := range tables {
			var n int64
			if err := tx.QueryRow(ctx, "select count(*) from "+table).Scan(&n); err != nil { // the name comes quoted from format
				return err
			}
			m.Rows[table] = n
		}
		q := gen.New(tx)
		if m.Version, err = version(ctx, tx); err != nil {
			return err
		}
		if _, ok := m.Rows["public.files"]; ok {
			if m.Files, err = q.StoredFiles(ctx); err != nil {
				return err
			}
		}
		if err := tx.QueryRow(ctx, "select pg_export_snapshot()").Scan(&m.ID); err != nil {
			return err
		}
		return fn(m)
	})
}

// Version is the number of the last migration of the real database, 0 before the first.
func (o *Owner) Version(ctx context.Context) (n int64, err error) {
	err = o.inside(ctx, o.name, pgx.TxOptions{}, func(tx pgx.Tx) error { n, err = version(ctx, tx); return err })
	return n, err
}

func version(ctx context.Context, tx pgx.Tx) (int64, error) {
	var migrated bool
	if err := tx.QueryRow(ctx, "select to_regclass('public.goose_db_version') is not null").Scan(&migrated); err != nil || !migrated {
		return 0, err
	}
	return gen.New(tx).SchemaVersion(ctx)
}

// Beside is the name of a database next to the real one.
func (o *Owner) Beside(suffix string) (string, error) {
	const longest = 63 // PostgreSQL cuts what is longer, and the rest could be the name of the real database
	name := o.name + "_" + suffix
	if len(name) > longest {
		return "", fmt.Errorf("the name of the database, %s, is too long: with _%s it has more than %d letters", o.name, suffix, longest)
	}
	return name, nil
}

// Create makes an empty database into which a dump can be loaded, and the roles that a dump mentions but does not
// contain. One of this name that a killed run left behind is removed.
func (o *Owner) Create(ctx context.Context, beside string) error {
	if err := o.Drop(ctx, beside); err != nil {
		return err
	}
	name := pgx.Identifier{beside}.Sanitize()
	statements := []string{"create database " + name + " template template0",
		"revoke temporary on database " + name + " from public"} // as the first migration does; rights of a database are not in a dump
	for _, p := range pools[:3] {
		statements = append(statements, "do $$ begin create role "+p.role+" login; exception when duplicate_object then null; end $$")
	}
	for _, statement := range statements {
		if _, err := o.conn.Exec(ctx, statement); err != nil {
			return err
		}
	}
	return nil
}

// Drop removes a database beside the real one.
func (o *Owner) Drop(ctx context.Context, beside string) error {
	if beside == o.name {
		return errors.New("the real database is never removed")
	}
	// Connections of a killed run. "With (force)" would end them too, but fails when PostgreSQL itself is cleaning there,
	// because only a superuser may stop that. Without it PostgreSQL does so by itself.
	if _, err := o.conn.Exec(ctx, "select pg_terminate_backend(pid, 5000) from pg_stat_activity where datname = $1 and usename = current_user", beside); err != nil {
		return err
	}
	_, err := o.conn.Exec(ctx, "drop database if exists "+pgx.Identifier{beside}.Sanitize())
	return err
}

// Users counts the connections to the real database. PostgreSQL counts one for a moment after it was closed, also our own,
// so this waits up to two seconds for them to go.
func (o *Owner) Users(ctx context.Context) (n int, err error) {
	for range 20 {
		err = o.conn.QueryRow(ctx, "select count(*) from pg_stat_activity where datname = $1 and usesysid is not null", o.name).Scan(&n)
		if err != nil || n == 0 {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	return n, err
}

// Replace puts the database beside in the place of the real one, which gets the name old. Both happen or none.
func (o *Owner) Replace(ctx context.Context, beside, old string) error {
	return pgx.BeginFunc(ctx, o.conn, func(tx pgx.Tx) error {
		for _, names := range [][2]string{{o.name, old}, {beside, o.name}} {
			if _, err := tx.Exec(ctx, "alter database "+pgx.Identifier{names[0]}.Sanitize()+" rename to "+pgx.Identifier{names[1]}.Sanitize()); err != nil {
				return err
			}
		}
		return nil
	})
}
