// Command trysignin is a server that can only sign in an app. It exists to try the way from the app to the browser
// and back on real devices (P0-06). It has one made-up person and must never hold real data.
//
//	docker run -d --rm --name signin-db -p 127.0.0.1:5439:5432 -e POSTGRES_PASSWORD=test postgres:18
//	go run ./server/cmd/trysignin
package main

import (
	"context"
	"crypto/rand"
	"flag"
	"log"
	"net/http"
	"net/url"
	"time"

	"github.com/google/uuid"

	"github.com/KevinPanchal2444/taskpro/server/internal/db"
	"github.com/KevinPanchal2444/taskpro/server/internal/identity"
)

func main() {
	database := flag.String("database", "postgres://postgres:test@127.0.0.1:5439/postgres?sslmode=disable", "an empty PostgreSQL")
	listen := flag.String("listen", "127.0.0.1:8089", "address and port")
	certificate := flag.String("certificate", "", "file with a certificate, to serve https")
	key := flag.String("key", "", "file with its key")
	flag.Parse()
	if err := serve(context.Background(), *database, *listen, *certificate, *key); err != nil {
		log.Fatal(err)
	}
}

func serve(ctx context.Context, database, listen, certificate, keyFile string) error {
	if err := db.Migrate(ctx, database, db.Migrations()); err != nil {
		return err
	}
	key := make([]byte, 32)
	_, _ = rand.Read(key)
	if err := db.SetPasswords(ctx, database, key); err != nil {
		return err
	}
	address, err := url.Parse(database)
	if err != nil {
		return err
	}
	address.User = nil
	server, err := db.Open(ctx, address.String(), key)
	if err != nil {
		return err
	}
	defer server.Close()
	var person uuid.UUID
	err = server.Auth(ctx, func(tx *db.Tx) error {
		return tx.QueryRow(ctx, `
			insert into auth.users (email, name) values ('test@example.com', 'Test Person')
			on conflict (email) do update set name = excluded.name returning id`).Scan(&person)
	})
	if err != nil {
		return err
	}
	apps, err := identity.NewApps(server, key)
	if err != nil {
		return err
	}
	log.Printf("%s, sign in as test@example.com with any password", listen)
	website := http.Server{Addr: listen, Handler: routes(apps, person), ReadHeaderTimeout: 5 * time.Second}
	if certificate != "" {
		return website.ListenAndServeTLS(certificate, keyFile)
	}
	return website.ListenAndServe()
}
