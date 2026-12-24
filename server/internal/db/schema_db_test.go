package db_test

import (
	"flag"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/KevinPanchal2444/taskpro/server/internal/crypto"
	"github.com/KevinPanchal2444/taskpro/server/internal/db"
	"github.com/KevinPanchal2444/taskpro/server/internal/db/dbtest"
)

var update = flag.Bool("update", false, "write schema.sql again")

const schemaFile = "schema.sql"

// schema.sql is what the migrations make. sqlc checks all queries against it.
func TestSchema(t *testing.T) {
	t.Parallel()
	admin := dbtest.New(t, "schema", db.Migrations())
	made := dump(t, admin)
	if *update {
		if err := os.WriteFile(schemaFile, []byte(made), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	committed, err := os.ReadFile(schemaFile)
	if err != nil {
		t.Fatal(err)
	}
	if made != string(committed) {
		t.Fatal("schema.sql is not what the migrations make. Nobody edits it; run: go run ./tools/dev gen")
	}
	conn := dbtest.Connect(t, admin)
	for _, byHand := range []string{
		"alter table tasks add column oops int",
		"grant update on events to taskpro_app",
		"alter table comments disable row level security",
		"create or replace function app.user_id() returns uuid language sql as 'select null::uuid'",
		"drop index " + query[string](t, conn, "select indexrelid::regclass::text from pg_index where not indisunique and indrelid = 'tasks'::regclass limit 1"),
	} {
		if _, err := conn.Exec(t.Context(), byHand); err != nil {
			t.Fatal(err)
		}
		changed := dump(t, admin)
		if changed == made {
			t.Errorf("not noticed: %s", byHand)
		}
		made = changed
	}
}

// Versions of the programs are no part of the schema.
var versionLines = regexp.MustCompile(`(?m)^-- Dumped .*\n`)

// container is where the PostgreSQL at this address runs.
func container(t *testing.T, address string) string {
	t.Helper()
	u, err := url.Parse(address)
	if err != nil {
		t.Fatal(err)
	}
	_, id, _ := strings.Cut(run(t, "docker", "ps", "--format", "{{.Ports}} {{.ID}}"), ":"+u.Port()+"->5432/tcp ")
	id, _, _ = strings.Cut(id, "\n")
	return strings.TrimSpace(id)
}

func dump(t *testing.T, address string) string {
	t.Helper()
	_, name, _ := strings.Cut(address, "@")
	_, name, _ = strings.Cut(name, "/")
	name, _, _ = strings.Cut(name, "?")
	// The key only has to be the same every time.
	out := run(t, "docker", "exec", container(t, address), "pg_dump", "-U", "postgres", "--schema-only", "--restrict-key=schema", name)
	return "-- Made from the migrations by `go run ./tools/dev gen`. Do not edit.\n" + versionLines.ReplaceAllString(strings.ReplaceAll(out, "\r\n", "\n"), "")
}

func run(t *testing.T, name string, args ...string) string {
	t.Helper()
	cmd := exec.Command(name, args...)
	var fault strings.Builder
	cmd.Stderr = &fault
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("%s: %v: %s", name, err, fault.String())
	}
	return string(out)
}

func sqlc(command, config string) (string, error) {
	path, err := filepath.Abs(config)
	if err != nil {
		return "", err
	}
	out, err := exec.Command("go", "-C", "../../../tools/sqlc", "tool", "sqlc", command, "-f", path).CombinedOutput()
	return string(out), err
}

func TestQueriesFitTheSchema(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("builds sqlc")
	}
	if out, err := sqlc("diff", "../../sqlc.yaml"); err != nil {
		t.Errorf("the code in gen is not up to date, run: go run ./tools/dev gen\n%v\n%s", err, out)
	}

	// sqlc reads the queries in another process. Without this, go test takes an old answer from its cache.
	queries, err := filepath.Glob("queries/*.sql")
	if err != nil || len(queries) == 0 {
		t.Fatal(queries, err)
	}
	for _, path := range append(queries, "../../sqlc.yaml") {
		if _, err := os.ReadFile(path); err != nil {
			t.Error(err)
		}
	}

	// The same set-up with a query that names a column that is not there.
	folder := t.TempDir()
	config, err := os.ReadFile("../../sqlc.yaml")
	if err != nil {
		t.Fatal(err)
	}
	schema, err := os.ReadFile(schemaFile)
	if err != nil {
		t.Fatal(err)
	}
	for name, content := range map[string]string{
		"sqlc.yaml":   strings.NewReplacer("internal/db/queries", "queries.sql", "internal/db/", "").Replace(string(config)),
		schemaFile:    string(schema),
		"queries.sql": "-- name: Broken :one\nselect no_such_column from tasks;\n",
	} {
		if err := os.WriteFile(filepath.Join(folder, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if out, err := sqlc("compile", filepath.Join(folder, "sqlc.yaml")); err == nil || !strings.Contains(out, `column "no_such_column" does not exist`) {
		t.Errorf("a missing column was not noticed: %v\n%s", err, out)
	}
}

// Only this package may connect to the database. Everybody else gets a transaction with a person in it.
func TestOnlyThisPackageConnects(t *testing.T) {
	connects := regexp.MustCompile(`"github\.com/jackc/pgx/v5/(pgxpool|stdlib|pgconn)"|"database/sql"|\bpgx\.(Connect|ParseConfig)|\w+ "github\.com/jackc/pgx/v5"|set_config\(`)
	seen := 0
	err := filepath.WalkDir("../..", func(path string, _ os.DirEntry, err error) error {
		slashed := filepath.ToSlash(path)
		if err != nil || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") || strings.HasPrefix(slashed, "../../internal/db/") {
			return err
		}
		seen++
		source, err := os.ReadFile(path)
		if found := connects.Find(source); found != nil {
			t.Errorf("%s uses %s; use a transaction of the package db", slashed, found)
		}
		return err
	})
	if err != nil || seen < 4 {
		t.Errorf("%d files read, %v", seen, err)
	}
}

func workerPassword(t *testing.T, key []byte) string {
	t.Helper()
	password, err := crypto.Password(key, crypto.DatabaseWorker)
	if err != nil {
		t.Fatal(err)
	}
	return password
}
