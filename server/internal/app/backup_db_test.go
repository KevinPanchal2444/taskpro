package app

import (
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/KevinPanchal2444/taskpro/server/internal/db"
	"github.com/KevinPanchal2444/taskpro/server/internal/db/dbtest"
)

// with adds migrations to those of this program, as a newer one would have them.
func with(t *testing.T, more map[string]string) fs.FS {
	t.Helper()
	all := fstest.MapFS{}
	for name, sql := range more {
		all[name] = &fstest.MapFile{Data: []byte("-- +goose Up\n" + sql)}
	}
	files, err := fs.Glob(db.Migrations(), "*.sql")
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range files {
		content, err := fs.ReadFile(db.Migrations(), file)
		if err != nil {
			t.Fatal(err)
		}
		all[file] = &fstest.MapFile{Data: content}
	}
	return all
}

// An update that fails in the middle: the old server goes on and starts again, nothing of the migrations is left, not even
// of a good one before the broken one, and there is a backup.
func TestFailedUpdate(t *testing.T) {
	dbtest.Tools(t)
	defer func(before string) { backupFolder = before }(backupFolder)
	backupFolder = filepath.Join(t.TempDir(), "missing")
	env, owner, admin := emptyDatabase(t, "app_update")
	env = append(env, owner)
	if err := Migrate(t.Context(), env, io.Discard); err != nil {
		t.Fatalf("a new installation needs no backup: %v", err)
	}
	address := serve(t, env[:len(env)-1])()
	conn := dbtest.Connect(t, admin)
	broken := with(t, map[string]string{"9997_good.sql": "create table half (id int);", "9998_broken.sql": "alter table half add column more int;\nselect 1 / 0;"})
	unchanged := func() {
		t.Helper()
		var version int
		var half bool
		if err := conn.QueryRow(t.Context(), "select max(version_id), to_regclass('half') is not null from goose_db_version").Scan(&version, &half); err != nil || version > 9000 || half {
			t.Errorf("version %d, half a migration %t, %v", version, half, err)
		}
		if status := ready(t, address); status != 200 {
			t.Errorf("the old server says %d", status)
		}
	}
	if err := migrate(t.Context(), env, io.Discard, broken); err == nil || !strings.Contains(err.Error(), "not changed, because the backup before it failed") {
		t.Errorf("without a folder for the backup: %v", err)
	}
	unchanged()

	backupFolder = t.TempDir()
	if err := migrate(t.Context(), env, io.Discard, broken); err == nil || !strings.Contains(err.Error(), "9998") || !strings.Contains(err.Error(), "division by zero") {
		t.Errorf("the message does not name the migration and the reason: %v", err)
	}
	unchanged()
	var before int
	if err := conn.QueryRow(t.Context(), "select max(version_id) from goose_db_version").Scan(&before); err != nil {
		t.Fatal(err)
	}
	made, err := filepath.Glob(filepath.Join(backupFolder, "*", "manifest.json"))
	if err != nil || len(made) != 1 {
		t.Fatalf("backups: %v %v", made, err)
	}
	if text, err := os.ReadFile(made[0]); err != nil || !strings.Contains(string(text), fmt.Sprintf(`"schema": %d,`, before)) {
		t.Errorf("not the version from before: %v %s", err, text)
	}
	if err := Migrate(t.Context(), env, io.Discard); err != nil { // the old version starts again
		t.Error(err)
	}
	if status := ready(t, serve(t, env[:len(env)-1])()); status != 200 {
		t.Errorf("the old server says %d after a restart", status)
	}
	if again, _ := filepath.Glob(filepath.Join(backupFolder, "*")); len(again) != 1 {
		t.Errorf("a backup without a change: %v", again)
	}
}

// The backup before an update reads a database that is older than this program. 6 is what the first testers have.
func TestUpdateFromTheFirstVersion(t *testing.T) {
	dbtest.Tools(t)
	defer func(before string) { backupFolder = before }(backupFolder)
	backupFolder = t.TempDir()
	defer func(before string) { filesFolder = before }(filesFolder)
	filesFolder = t.TempDir()
	env, owner, admin := emptyDatabase(t, "app_first_version")
	env = append(env, owner)
	first := with(t, nil).(fstest.MapFS)
	for name := range first {
		if name > "0007" {
			delete(first, name)
		}
	}
	if err := migrate(t.Context(), env, io.Discard, first); err != nil {
		t.Fatal(err)
	}
	dbtest.Fill(t, admin)
	if err := Migrate(t.Context(), env, io.Discard); err != nil {
		t.Fatal(err)
	}
	made, err := filepath.Glob(filepath.Join(backupFolder, "*", "manifest.json"))
	if err != nil || len(made) != 1 {
		t.Fatalf("backups: %v %v", made, err)
	}
	if text, err := os.ReadFile(made[0]); err != nil || !strings.Contains(string(text), `"schema": 6,`) || !strings.Contains(string(text), `"fopen"`) {
		t.Errorf("not the backup of the first version, or without its lost files: %v %s", err, text)
	}
}

func TestCommandsOfTheOwner(t *testing.T) {
	env := needed("TASKPRO_DB_OWNER=postgres://taskpro_owner:MARKED@127.0.0.1:1/taskpro")
	if err := Backup(t.Context(), env, "5h", io.Discard); err == nil || !strings.Contains(err.Error(), "--every: wrong value") {
		t.Errorf("every five hours: %v", err)
	}
	for name, err := range map[string]error{"backup": Backup(t.Context(), env, "", io.Discard), "restore": Restore(t.Context(), env, "latest", false, nil, io.Discard)} {
		if err == nil || !strings.Contains(err.Error(), "127.0.0.1:1") || strings.Contains(err.Error(), "MARKED") {
			t.Errorf("%s without a database: %v", name, err)
		}
	}
}
