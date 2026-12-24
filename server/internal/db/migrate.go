package db

import (
	"context"
	"embed"
	"errors"
	"fmt"
	"io/fs"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
	"github.com/pressly/goose/v3/lock"

	"github.com/KevinPanchal2444/taskpro/server/internal/crypto"
	"github.com/KevinPanchal2444/taskpro/server/internal/db/gen"
)

//go:embed migrations/*.sql
var files embed.FS

// Migrations are the SQL files, oldest first.
func Migrations() fs.FS {
	sub, err := fs.Sub(files, "migrations")
	if err != nil {
		panic(err) // the folder is part of the program
	}
	return sub
}

// Newest is the number of the last migration, which is the version of a database after all of them.
func Newest(migrations fs.FS) (int64, error) {
	names, err := fs.Glob(migrations, "*.sql")
	if err != nil {
		return 0, err
	}
	return goose.NumericComponent(names[len(names)-1])
}

// Migrate brings a database up to date. The role in url must own the database. If another one is migrating, it
// waits up to five minutes. SetPasswords comes after it.
func Migrate(ctx context.Context, url string, migrations fs.FS) error {
	config, err := pgx.ParseConfig(url)
	if err != nil {
		return errAddress
	}
	// A migration gives up instead of blocking everybody who comes after it.
	config.RuntimeParams["lock_timeout"] = "5s"
	conn := stdlib.OpenDB(*config)
	defer conn.Close()
	locker, err := lock.NewPostgresSessionLocker(lock.WithLockTimeout(1, 300))
	if err != nil {
		return err
	}
	provider, err := goose.NewProvider(goose.DialectPostgres, conn, migrations, goose.WithSessionLocker(locker))
	if err != nil {
		return err
	}
	if _, err = provider.Up(ctx); err != nil {
		return err
	}
	version, err := provider.GetDBVersion(ctx)
	if err != nil {
		return err
	}
	sources := provider.ListSources()
	return versionFault(version, sources[len(sources)-1].Version)
}

// SetPasswords gives the three roles of the server the passwords that belong to the secret key. A role can change its
// own settings for good; those go back to none, because the server names all that it needs when it connects.
// The role in url must own the database.
func SetPasswords(ctx context.Context, url string, secretKey []byte) error {
	config, err := pgx.ParseConfig(url)
	if err != nil {
		return errAddress
	}
	conn, err := pgx.ConnectConfig(ctx, config)
	if err != nil {
		return err
	}
	defer conn.Close(context.WithoutCancel(ctx))
	return pgx.BeginFunc(ctx, conn, func(tx pgx.Tx) error {
		// PostgreSQL refuses two changes of one role at the same moment.
		if _, err := tx.Exec(ctx, "select pg_advisory_xact_lock(hashtextextended('taskpro passwords', 0))"); err != nil {
			return err
		}
		for _, p := range pools[:3] {
			password, err := crypto.Password(secretKey, p.purpose)
			if err != nil {
				return err
			}
			verifier, err := crypto.PasswordVerifier(password)
			if err != nil {
				return err
			}
			// This statement takes no parameters. The verifier has only letters, digits and $:/+=.
			if _, err := tx.Exec(ctx, "alter role "+p.role+" password '"+verifier+"'"); err != nil {
				return fmt.Errorf("password of %s: %w", p.role, err)
			}
			if _, err := tx.Exec(ctx, "alter role "+p.role+" reset all"); err != nil {
				return fmt.Errorf("settings of %s: %w", p.role, err)
			}
		}
		return nil
	})
}

// CheckVersion compares the migrations in the database with those in this program.
func (d *DB) CheckVersion(ctx context.Context) error {
	known, err := Newest(Migrations())
	if err != nil {
		return err
	}
	var version int64
	err = with(ctx, d.check, func(conn *pgxpool.Conn) (err error) {
		version, err = gen.New(conn).SchemaVersion(ctx)
		return err
	})
	var fault *pgconn.PgError
	const passwordRefused, noSuchTable = "28P01", "42P01"
	switch {
	case errors.As(err, &fault) && (fault.Code == passwordRefused || fault.Code == noSuchTable):
		return fmt.Errorf("the database is not prepared for this secret key: run `taskpro migrate` with the same TASKPRO_SECRET_KEY (%w)", err)
	case errors.Is(err, ErrBusy):
		return fmt.Errorf("%w: %w", ErrNotThere, err)
	case err != nil:
		return err
	}
	return versionFault(version, known)
}

func versionFault(version, known int64) error {
	switch {
	case version < known:
		return fmt.Errorf("the database has version %d, this program needs %d: run `taskpro migrate`", version, known)
	case version > known:
		return fmt.Errorf("the database has version %d, this program knows only %d: start the newer Taskpro that changed the database, or restore the backup from before", version, known)
	}
	return nil
}
