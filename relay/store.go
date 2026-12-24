package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"embed"
	"encoding/base64"
	"io/fs"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
)

//go:embed migrations/*.sql
var migrations embed.FS

func migrate(ctx context.Context, url string) error {
	files, err := fs.Sub(migrations, "migrations")
	if err != nil {
		return err
	}
	conn, err := sql.Open("pgx", url)
	if err != nil {
		return err
	}
	defer conn.Close()
	provider, err := goose.NewProvider(goose.DialectPostgres, conn, files)
	if err != nil {
		return err
	}
	_, err = provider.Up(ctx)
	return err
}

type store struct{ pool *pgxpool.Pool }

type digest = [sha256.Size]byte

type device struct{ system, id string }

// add stores a device and answers its new handle. The same device may be added again: one phone can belong to several
// people or servers, and an answer telling that a device is known already would help an attacker.
func (s store) add(ctx context.Context, d device, serverKey []byte) (string, error) {
	random := make([]byte, 32)
	_, _ = rand.Read(random) // never fails, it stops the program instead
	handle := base64.RawURLEncoding.EncodeToString(random)
	hash, key := sha256.Sum256([]byte(handle)), sha256.Sum256(serverKey)
	_, err := s.pool.Exec(ctx, `insert into devices (handle, system, device, server_key) values ($1, $2, $3, $4)`,
		hash[:], d.system, d.id, key[:])
	return handle, err
}

// find answers the devices of these handles that were registered with this server key. A foreign handle is missing
// from the answer in the same way as one that does not exist.
func (s store) find(ctx context.Context, handles []digest, serverKey []byte) (map[digest]device, error) {
	key := sha256.Sum256(serverKey)
	rows, err := s.pool.Query(ctx, `select handle, system, device from devices where handle = any ($1) and server_key = $2`,
		list(handles), key[:])
	if err != nil {
		return nil, err
	}
	found := map[digest]device{}
	var handle []byte
	var d device
	_, err = pgx.ForEachRow(rows, []any{&handle, &d.system, &d.id}, func() error {
		found[digest(handle)] = d
		return nil
	})
	return found, err
}

// used notes the day. Only the first message of a day writes.
func (s store) used(ctx context.Context, handles []digest) error {
	_, err := s.pool.Exec(ctx, `update devices set last_used = current_date where handle = any ($1) and last_used <> current_date`, list(handles))
	return err
}

func (s store) forget(ctx context.Context, handles []digest) error {
	_, err := s.pool.Exec(ctx, `delete from devices where handle = any ($1)`, list(handles))
	return err
}

// list is the form in which the database driver takes a list of bytea.
func list(digests []digest) [][]byte {
	out := make([][]byte, len(digests))
	for i := range digests {
		out[i] = digests[i][:]
	}
	return out
}
