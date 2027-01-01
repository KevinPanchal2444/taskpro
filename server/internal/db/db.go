// Package db holds the database: its migrations, the connections, and the SQL of the server.
package db

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgconn/ctxwatch"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"

	"github.com/KevinPanchal2444/taskpro/server/internal/crypto"
	"github.com/KevinPanchal2444/taskpro/server/internal/db/gen"
)

// ErrBusy means that a connection, a lock or a statement took too long, that two changes blocked each other, or that PostgreSQL restarts. Trying again later can help.
var ErrBusy = errors.New("the database is busy")

// ErrNotThere means that nobody answers at the address, or that PostgreSQL is still starting.
var ErrNotThere = errors.New("the database does not answer")

// The reason is left out, because it can contain a part of the password.
var errAddress = errors.New("the address of the database cannot be read; expected something like postgres://db:5432/taskpro")

const longestWait = 2 * time.Second // for a connection

// Together 33 connections. PostgreSQL allows 50; the rest is for migrate, backup, doctor and people.
var pools = [4]struct {
	role                          string
	purpose                       crypto.Purpose
	connections                   int32
	statementTimeout, idleTimeout string
}{
	{"taskpro_app", crypto.DatabaseApp, 16, "15s", "30s"},
	{"taskpro_auth", crypto.DatabaseAuth, 6, "15s", "30s"},
	{"taskpro_worker", crypto.DatabaseWorker, 10, "10min", "1min"},
	{"taskpro_worker", crypto.DatabaseWorker, 1, "2s", "2s"}, // for CheckVersion, also while ten jobs run
}

// addressFault names a file that the address mentions and that cannot be read, such as sslrootcert. A name of a file is no secret.
func addressFault(err error) error {
	if file, ok := errors.AsType[*fs.PathError](err); ok {
		return fmt.Errorf("the address of the database names a file that cannot be read: %w", file)
	}
	return errAddress
}

// DB is the only way of the server to its database. It hands out transactions, never a connection.
type DB struct{ app, auth, worker, check *pgxpool.Pool }

// Open connects to the database and checks its version. The address has no name and password: the server uses
// its own three roles, and must never have the rights of the owner.
func Open(ctx context.Context, address string, secretKey []byte) (*DB, error) {
	u, err := url.Parse(address)
	if err != nil || u.Scheme != "postgres" && u.Scheme != "postgresql" {
		return nil, errAddress
	}
	if u.User != nil || u.Query().Has("user") || u.Query().Has("password") {
		return nil, errors.New("the address of the database must not contain a name or password: the server uses roles of its own and must not have the owner's rights; only `taskpro migrate` and `taskpro backup` get the owner's address")
	}
	d := &DB{}
	for i, pool := range []**pgxpool.Pool{&d.app, &d.auth, &d.worker, &d.check} {
		config, err := pgxpool.ParseConfig(address)
		if err != nil {
			return nil, addressFault(err)
		}
		p := pools[i]
		config.MaxConns = p.connections
		config.ConnConfig.User = p.role
		if config.ConnConfig.Password, err = crypto.Password(secretKey, p.purpose); err != nil {
			return nil, err
		}
		config.ConnConfig.RuntimeParams["statement_timeout"] = p.statementTimeout
		config.ConnConfig.RuntimeParams["lock_timeout"] = "5s"
		config.ConnConfig.RuntimeParams["idle_in_transaction_session_timeout"] = p.idleTimeout
		config.AfterRelease = clean
		config.ConnConfig.Tracer = stopwatch{}
		// A cancelled request stops its statement in PostgreSQL and keeps the connection. The default only hangs up.
		config.ConnConfig.BuildContextWatcherHandler = func(conn *pgconn.PgConn) ctxwatch.Handler {
			return &pgconn.CancelRequestContextWatcherHandler{Conn: conn, DeadlineDelay: time.Second}
		}
		if *pool, err = pgxpool.NewWithConfig(ctx, config); err != nil {
			d.Close()
			return nil, err
		}
	}
	if err := d.CheckVersion(ctx); err != nil {
		d.Close()
		return nil, err
	}
	return d, nil
}

// clean takes away what a query left in the connection, so that it never reaches the next person. No query should
// leave anything; this is for the one that does. It runs after the answer, so nobody waits for it.
func clean(conn *pgx.Conn) bool {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	return conn.PgConn().Exec(ctx, "reset all; close all; select pg_advisory_unlock_all()").Close() == nil // otherwise it is closed
}

var querySeconds = promauto.NewHistogramVec(prometheus.HistogramOpts{Name: "taskpro_db_query_seconds",
	Help:    "How long queries take, by name. Those without a name, such as begin and commit, are \"other\".",
	Buckets: []float64{.001, .005, .02, .05, .1, .2, .5, 1, 5, 15}}, []string{"query"})

// stopwatch measures every query.
type stopwatch struct{}

type running struct {
	name  string
	start time.Time
}

type runningKey struct{}

func (stopwatch) TraceQueryStart(ctx context.Context, _ *pgx.Conn, query pgx.TraceQueryStartData) context.Context {
	name := "other"
	if named, ok := strings.CutPrefix(query.SQL, "-- name: "); ok { // sqlc begins its queries with this line, River's too
		name = strings.Fields(named)[0]
	}
	return context.WithValue(ctx, runningKey{}, running{name, time.Now()})
}

func (stopwatch) TraceQueryEnd(ctx context.Context, _ *pgx.Conn, _ pgx.TraceQueryEndData) {
	r := ctx.Value(runningKey{}).(running)
	querySeconds.WithLabelValues(r.name).Observe(time.Since(r.start).Seconds())
}

// PoolUse says how many connections of a pool are in use.
type PoolUse struct {
	Pool       string
	InUse, Max int32
}

func (d *DB) PoolUse() []PoolUse {
	use := make([]PoolUse, 0, len(pools))
	for name, pool := range map[string]*pgxpool.Pool{"app": d.app, "auth": d.auth, "worker": d.worker, "check": d.check} {
		stat := pool.Stat()
		use = append(use, PoolUse{name, stat.AcquiredConns(), stat.MaxConns()})
	}
	return use
}

// Close waits until all connections are given back.
func (d *DB) Close() {
	for _, pool := range []*pgxpool.Pool{d.app, d.auth, d.worker, d.check} {
		if pool != nil {
			pool.Close()
		}
	}
}

// Tx is a running transaction. Only this package begins and ends it.
type Tx struct {
	*gen.Queries
	gen.DBTX
	NewestEvent int64 // number of the last event that this transaction has written, set by feed.Add
}

// Who a transaction is for. Workspace is empty only before there is one.
type Who struct {
	User, Workspace uuid.UUID
	OnlyReads       bool // Change then fails at the first thing that it writes
}

// Read runs fn on one moment of the workspace, as this person. It cannot change anything.
func (d *DB) Read(ctx context.Context, who Who, fn func(*Tx) error) error {
	return d.as(ctx, who, "begin isolation level repeatable read read only", fn)
}

// Search is Read for the search, whose statements may take 3 seconds.
func (d *DB) Search(ctx context.Context, who Who, fn func(*Tx) error) error {
	return d.as(ctx, who, "begin isolation level repeatable read read only; set local statement_timeout = '3s'", fn)
}

// Change runs fn as this person, and keeps what it wrote only if it returns no error.
func (d *DB) Change(ctx context.Context, who Who, fn func(*Tx) error) error {
	begin := "begin"
	if who.OnlyReads {
		begin = "begin read only"
	}
	return d.as(ctx, who, begin, fn)
}

func (d *DB) as(ctx context.Context, who Who, begin string, fn func(*Tx) error) error {
	if who.User == uuid.Nil {
		return errors.New("a transaction in a workspace needs a person")
	}
	// One trip for both statements. They take no parameters; a UUID as text cannot break out of the quotes.
	return transaction(ctx, d.app, fmt.Sprintf("%s; select set_config('app.user_id', '%s', true), set_config('app.workspace_id', '%s', true)",
		begin, who.User, who.Workspace), fn)
}

// Auth runs fn with the rights for accounts and sessions, and keeps what it wrote only if it returns no error.
func (d *DB) Auth(ctx context.Context, fn func(*Tx) error) error {
	return transaction(ctx, d.auth, "begin", fn)
}

// AuthQuery is Auth for a single query, which saves the trips for begin and commit.
func (d *DB) AuthQuery(ctx context.Context, fn func(*gen.Queries) error) error {
	return with(ctx, d.auth, func(conn *pgxpool.Conn) error { return fn(gen.New(conn)) })
}

// Work runs fn with the rights of background jobs, and keeps what it wrote only if it returns no error.
func (d *DB) Work(ctx context.Context, fn func(*Tx) error) error {
	return transaction(ctx, d.worker, "begin", fn)
}

func transaction(ctx context.Context, pool *pgxpool.Pool, begin string, fn func(*Tx) error) error {
	return with(ctx, pool, func(conn *pgxpool.Conn) error {
		tx, err := conn.BeginTx(ctx, pgx.TxOptions{BeginQuery: begin})
		if err != nil {
			return err
		}
		// Runs after a panic too, and also when the request is cancelled. After the commit it does nothing.
		defer func() {
			ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Second)
			defer cancel()
			_ = tx.Rollback(ctx) // if it fails, the connection is closed
		}()
		if err := fn(&Tx{Queries: gen.New(tx), DBTX: tx}); err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err // a commit that fails would cost the connection
		}
		return tx.Commit(ctx)
	})
}

// with lends a connection to fn and names the faults of the database that pass by themselves.
func with(ctx context.Context, pool *pgxpool.Pool, fn func(*pgxpool.Conn) error) error {
	waiting, cancel := context.WithTimeout(ctx, longestWait)
	conn, err := pool.Acquire(waiting)
	cancel()
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) && ctx.Err() == nil {
			return fmt.Errorf("%w: no free connection: %w", ErrBusy, err)
		}
		const starting = "57P03"
		_, connecting := errors.AsType[*pgconn.ConnectError](err)
		if fault, answered := errors.AsType[*pgconn.PgError](err); connecting && (!answered || fault.Code == starting) {
			return fmt.Errorf("%w: %w", ErrNotThere, err)
		}
		return err
	}
	defer conn.Release()
	err = fn(conn)
	fault, ok := errors.AsType[*pgconn.PgError](err)
	if !ok {
		return err
	}
	const lockTimeout, deadlock, restarting, cancelled = "55P03", "40P01", "57P01", "57014"
	switch fault.Code {
	case cancelled: // by the time limit of the statement, or because the request has ended
		if ctx.Err() != nil {
			return fmt.Errorf("%w: %w", ctx.Err(), err)
		}
		fallthrough
	case lockTimeout, deadlock, restarting:
		return fmt.Errorf("%w: %w", ErrBusy, err)
	}
	return err
}

// Refused says with which code PostgreSQL refused a statement, and by which constraint. Both are empty for other errors.
func Refused(err error) (code, constraint string) {
	if fault, ok := errors.AsType[*pgconn.PgError](err); ok {
		return fault.Code, fault.ConstraintName
	}
	return "", ""
}
