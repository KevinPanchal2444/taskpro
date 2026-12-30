package backup

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"filippo.io/age"
	"github.com/jackc/pgx/v5"

	"github.com/KevinPanchal2444/taskpro/server/internal/db"
	"github.com/KevinPanchal2444/taskpro/server/internal/db/dbtest"
)

func TestMain(m *testing.M) { dbtest.Main(m) }

const (
	ann, example = "00000000-0000-7000-8000-000000000001", "00000000-0000-7000-8000-000000000002"
	kept, lost   = "0198f3c1-0000-7000-8000-000000000001", "0198f3c1-0000-7000-8000-000000000002"
	content      = "Only for the eyes of Ann."
)

// installation is a place with one person, one workspace, a file on the disk, and something of everything that a restore
// must put in order.
func installation(t *testing.T, owner string) (Place, *pgx.Conn) {
	t.Helper()
	if err := db.Migrate(t.Context(), owner, db.Migrations()); err != nil {
		t.Fatal(err)
	}
	p := elsewhere(t, owner, t.TempDir())
	conn := dbtest.Connect(t, dbtest.Admin(t, owner))
	if _, err := conn.Exec(t.Context(), fmt.Sprintf(`
		insert into auth.instance_settings (setup_completed_at) values (now());
		insert into auth.users (id, email, name) values ('%[1]s', 'ann@example.com', 'Ann');
		insert into workspaces (id, name, slug) values ('%[2]s', 'Example', 'example');
		insert into workspace_members (workspace_id, user_id, role) values ('%[2]s', '%[1]s', 'owner');
		insert into auth.sessions (user_id, kind, token_hash, token_expires_at, expires_at) values ('%[1]s', 'web', 'x', now() + '1 day', now() + '1 day');
		insert into auth.api_tokens (user_id, workspace_id, name, token_hash, scopes, expires_at, revoked_at) values
			('%[1]s', '%[2]s', 'Report', 'a', '{read}', now() + '1 day', null), ('%[1]s', '%[2]s', 'Revoked', 'b', '{read}', now() + '1 day', now());
		insert into river.river_job (kind, args, state, finalized_at) values ('send_mail', '{}', 'available', null), ('send_mail', '{}', 'running', null),
			('send_mail', '{}', 'retryable', null), ('send_mail', '{}', 'completed', now());
		insert into notifications (workspace_id, user_id, kind, dedupe_key) values ('%[2]s', '%[1]s', 'assigned', 'x');
		insert into webhooks (id, workspace_id, url, secret_sealed, event_kinds, created_by) values ('%[1]s', '%[2]s', 'https://x.test', 'x', '{task.created}', '%[1]s');
		insert into webhook_deliveries (workspace_id, webhook_id, event_seq, state) values ('%[2]s', '%[1]s', 1, 'waiting'), ('%[2]s', '%[1]s', 2, 'sent')`, ann, example)); err != nil {
		t.Fatal(err)
	}
	upload(t, p, conn, kept, true)
	return p, conn
}

// elsewhere is a machine with this database, no files, and these backups.
func elsewhere(t *testing.T, address, backups string) Place {
	t.Helper()
	owner, err := db.OpenOwner(t.Context(), address, func() { t.Error("another one has the database") })
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(owner.Close)
	return Place{Owner: owner, Folder: backups, Files: t.TempDir(), Version: "1.0.0", Log: slog.New(slog.NewTextHandler(t.Output(), nil))}
}

func upload(t *testing.T, p Place, conn *pgx.Conn, key string, onDisk bool) {
	t.Helper()
	sum := sha256.Sum256([]byte(content))
	if _, err := conn.Exec(t.Context(), `insert into files (workspace_id, uploaded_by, name, content_type, size_bytes, sha256, storage_key)
		values ($1, $2, 'note.txt', 'text/plain', $3, $4, $5)`, example, ann, len(content), sum[:], key); err != nil {
		t.Fatal(err)
	}
	if onDisk {
		write(t, filepath.Join(p.Files, "01", "98", key), content)
	}
}

func write(t *testing.T, name, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(name), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(name, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

func ask[T any](t *testing.T, conn *pgx.Conn, sql string, args ...any) (answer T) {
	t.Helper()
	if err := conn.QueryRow(t.Context(), sql, args...).Scan(&answer); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
	return answer
}

func databases(t *testing.T, conn *pgx.Conn, prefix string) []string {
	t.Helper()
	return ask[[]string](t, conn, "select coalesce(array_agg(datname::text order by datname), '{}') from pg_database where datname like $1 || '%'", prefix)
}

var noon = time.Date(2027, 3, 1, 12, 0, 0, 0, time.UTC)

// A backup of an installation in use, plain and encrypted, on another machine that has nothing yet.
func TestRestoreOnAnotherMachine(t *testing.T) {
	dbtest.Tools(t)
	other := dbtest.Lasting(t)
	key, err := age.GenerateHybridIdentity()
	if err != nil {
		t.Fatal(err)
	}
	private := "# created by age-keygen\n" + key.String()
	wrong, _ := age.GenerateHybridIdentity()
	for _, encrypted := range []bool{false, true} {
		name := fmt.Sprintf("elsewhere_%t", encrypted)
		p, conn := installation(t, dbtest.Empty(t, name))
		if encrypted {
			p.PublicKey = key.Recipient().String()
		}
		epoch := ask[string](t, conn, "select feed_epoch::text from auth.instance_settings")
		if _, err := conn.Exec(t.Context(), "update files set content_type = 'image/png', width = 1, height = 1, has_thumbnail = true where storage_key = $1", kept); err != nil {
			t.Fatal(err)
		}
		if _, err := conn.Exec(t.Context(), "insert into auth.lost_contents values ('old note', now() - interval '6 days')"); err != nil {
			t.Fatal(err)
		}

		// Somebody works all the time: a workspace and its counter come together, so the backup has both or none.
		working, stop := context.WithCancel(t.Context())
		ended := make(chan int)
		busy := dbtest.Connect(t, dbtest.Admin(t, p.Owner.Address(name)))
		go func() {
			n := 0
			for ; working.Err() == nil; n++ {
				_, _ = busy.Exec(context.Background(), `with w as (insert into workspaces (name, slug) values ('Busy', 'busy-' || $1::int) returning id)
					insert into auth.security_events (kind) select 'busy' from w`, n)
			}
			ended <- n
		}()
		b, err := p.Make(t.Context(), noon)
		stop()
		if n := <-ended; err != nil || n == 0 || b.Rows["public.workspaces"] > int64(n) {
			t.Fatalf("%v, %d changes, %v", err, n, b.Rows)
		}
		if encrypted {
			err := filepath.WalkDir(p.Folder, func(name string, entry fs.DirEntry, err error) error {
				if err != nil || entry.IsDir() || entry.Name() == manifestName {
					return err
				}
				text, err := os.ReadFile(name)
				if !bytes.HasPrefix(text, []byte("age-encryption.org/")) || bytes.Contains(text, []byte(content)) || bytes.Contains(text, []byte("PGDMP")) {
					t.Errorf("%s is not encrypted", name)
				}
				return err
			})
			if err != nil {
				t.Fatal(err)
			}
		}

		there := elsewhere(t, other.Empty(t, name), p.Folder)
		if encrypted {
			for given, want := range map[string]string{"": "no private key was given", wrong.String(): "belongs to " + short(wrong.Recipient().String())} {
				if err := there.Restore(t.Context(), noon, "latest", false, strings.NewReader(given), io.Discard); err == nil || !strings.Contains(err.Error(), want) {
					t.Errorf("without the right key: %v", err)
				}
			}
		}
		var out strings.Builder
		if err := there.Restore(t.Context(), noon, "latest", false, strings.NewReader(private), &out); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(out.String(), `ann@example.com, workspace example: "Report"`) || strings.Contains(out.String(), "Revoked") || strings.Contains(out.String(), "dropdb") {
			t.Errorf("it says: %s", &out)
		}
		now := dbtest.Connect(t, dbtest.Admin(t, there.Owner.Address(name)))
		if got := databases(t, now, name); !slices.Equal(got, []string{name}) {
			t.Errorf("databases %v", got)
		}
		if text, err := os.ReadFile(filepath.Join(there.Files, "01", "98", kept)); err != nil || string(text) != content {
			t.Errorf("the file: %q %v", text, err)
		}
		if n := ask[int64](t, now, "select count(*) from workspaces"); n != b.Rows["public.workspaces"] || n != 1+ask[int64](t, now, "select count(*) from auth.security_events where kind = 'busy'") {
			t.Errorf("%d workspaces, not of one moment", n)
		}
		for question, want := range map[string]int{
			"select count(*) from auth.sessions where ended_at is null":           0,
			"select count(*) from river.river_job where finalized_at is null":     1,
			"select count(*) from river.river_job where finalized_at is not null": 1,
			"select count(*) from river.river_job j join files f on j.args = jsonb_build_object('file', f.id) and j.kind = 'make_thumbnail' and j.queue = 'pictures' and j.priority = 4 and not f.has_thumbnail": 1,
			"select count(*) from auth.lost_contents":                                                                                          0,
			"select count(*) from webhook_deliveries where state = 'waiting'":                                                                  0,
			"select count(*) from webhook_deliveries":                                                                                          1,
			"select count(*) from notifications where emailed_at is null or pushed_at is null":                                                 0,
			"select count(*) from auth.security_events where kind = 'restored'":                                                                1,
			"select count(*) from auth.instance_settings where feed_epoch = '" + epoch + "'":                                                   0,
			"select count(*) from auth.instance_settings where last_backup_at = '" + noon.Format(time.RFC3339) + "' and last_backup_bytes > 0": 1,
			"select has_database_privilege('taskpro_app', current_database(), 'temporary')::int":                                               0,
			"select count(*) from pg_class where relname = 'users' and relowner <> 'taskpro_owner'::regrole":                                   0,
		} {
			if got := ask[int](t, now, question); got != want {
				t.Errorf("%s: %d, not %d", question, got, want)
			}
		}
		// The server can use it, with a key of its own.
		if err := db.SetPasswords(t.Context(), there.Owner.Address(name), dbtest.Key); err != nil {
			t.Fatal(err)
		}
		bare := strings.Replace(there.Owner.Address(name), "taskpro_owner:test@", "", 1)
		server, err := db.Open(t.Context(), bare, dbtest.Key)
		if err != nil {
			t.Fatal(err)
		}
		server.Close()
	}
}

// Each refusal says what to do, and leaves the database as it was.
func TestRestoreRefuses(t *testing.T) {
	dbtest.Tools(t)
	p, conn := installation(t, dbtest.Empty(t, "refuses"))
	b, err := p.Make(t.Context(), noon)
	if err != nil {
		t.Fatal(err)
	}
	folder := filepath.Join(p.Folder, b.name)
	target := elsewhere(t, dbtest.Empty(t, "refuses_empty"), p.Folder)
	changed := func(m manifest) string {
		text, err := json.Marshal(m)
		if err != nil {
			t.Fatal(err)
		}
		return string(text)
	}
	newer, fewer := b.manifest, b.manifest
	newer.Schema, newer.Version = 9999, "9.0.0"
	fewer.Rows = maps.Clone(b.Rows)
	fewer.Rows["auth.users"]++
	dump, err := os.ReadFile(filepath.Join(folder, "database.dump"))
	if err != nil {
		t.Fatal(err)
	}
	half := b.manifest // with the right checksum, so that pg_restore has to find it
	half.Dump.SHA256 = fmt.Sprintf("%x", sha256.Sum256(dump[:len(dump)/2]))
	file := filepath.Join(p.Folder, "files", "01", "98", kept)
	for _, test := range []struct {
		name  string
		files map[string]string // empty: removed
		which string
		want  string
	}{
		{"a damaged dump", map[string]string{filepath.Join(folder, "database.dump"): string(dump[:len(dump)-1]) + "x"}, "latest", "database.dump is damaged or was changed"},
		{"half a dump", map[string]string{filepath.Join(folder, "database.dump"): string(dump[:len(dump)/2]), filepath.Join(folder, manifestName): changed(half)}, "latest", "the dump cannot be loaded"},
		{"a changed file", map[string]string{file: strings.ToUpper(content)}, "latest", kept + " is damaged or was changed"},
		{"a missing file", map[string]string{file: ""}, "latest", kept + " is missing"},
		{"another number of rows", map[string]string{filepath.Join(folder, manifestName): changed(fewer)}, "latest", "auth.users has 1 rows instead of 2"},
		{"a newer version", map[string]string{filepath.Join(folder, manifestName): changed(newer)}, "latest", "made by Taskpro 9.0.0, whose database has version 9999"},
		{"no manifest", map[string]string{filepath.Join(folder, manifestName): ""}, b.name, "no manifest.json, so it was never finished. The folder has no complete backup"},
		{"another name", nil, "2027-01-01T00-00-00Z", "there is no backup 2027-01-01T00-00-00Z. Complete are: " + b.name},
	} {
		before := map[string]string{}
		for name, text := range test.files {
			old, err := os.ReadFile(name)
			if err != nil {
				t.Fatal(err)
			}
			before[name] = string(old)
			if text == "" {
				err = os.Remove(name)
			} else {
				err = os.WriteFile(name, []byte(text), 0o600)
			}
			if err != nil {
				t.Fatal(err)
			}
		}
		if err := target.Restore(t.Context(), noon, test.which, false, nil, io.Discard); err == nil || !strings.Contains(err.Error(), test.want) {
			t.Errorf("%s: %v", test.name, err)
		}
		for name, text := range before {
			write(t, name, text)
		}
	}
	if got := databases(t, conn, "refuses_empty"); len(got) != 1 {
		t.Errorf("databases %v are left", got)
	}

	// The filled database: refused, refused while somebody uses it, and at last kept under another name.
	if err := p.Restore(t.Context(), noon, "latest", false, nil, io.Discard); err == nil || !strings.Contains(err.Error(), "is not empty, so nothing was changed. With --replace") {
		t.Errorf("a filled database: %v", err)
	}
	if err := p.Restore(t.Context(), noon, "latest", true, nil, io.Discard); err == nil || !strings.Contains(err.Error(), "has 1 connections, so nothing was changed. Stop") {
		t.Errorf("a database in use: %v", err)
	}
	if _, err := conn.Exec(t.Context(), "update auth.users set name = 'After the backup'"); err != nil {
		t.Fatal(err)
	}
	time.AfterFunc(300*time.Millisecond, func() { _ = conn.Close(context.Background()) }) // as from a server that is just stopping
	var out strings.Builder
	if err := p.Restore(t.Context(), noon, "latest", true, nil, &out); err != nil {
		t.Fatal(err)
	}
	old := "refuses_before_20270301t120000"
	if !strings.Contains(out.String(), "dropdb -U taskpro_owner "+old) {
		t.Errorf("it says: %s", &out)
	}
	for database, want := range map[string]string{"refuses": "Ann", old: "After the backup"} {
		if got := ask[string](t, dbtest.Connect(t, dbtest.Admin(t, p.Owner.Address(database))), "select name from auth.users"); got != want {
			t.Errorf("%s has %q", database, got)
		}
	}
}

func TestRun(t *testing.T) {
	dbtest.Tools(t)
	p, conn := installation(t, dbtest.Empty(t, "regular"))
	upload(t, p, conn, lost, false)
	// What a killed backup and a killed restore leave, and something of the administrator.
	if err := p.Owner.Create(t.Context(), "regular_restoring"); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(p.Folder, "2027-02-28T02-30-00Z", "database.dump"), "half")
	write(t, filepath.Join(p.Folder, "files", "01", "98", "0198f3c1.part"), "half")
	write(t, filepath.Join(p.Folder, "readme.txt"), "ours")
	run := func(now time.Time) error { return p.Run(t.Context(), now, 2, 0) }
	look := func(want ...string) {
		t.Helper()
		var got []string
		entries, err := os.ReadDir(p.Folder)
		if err != nil {
			t.Fatal(err)
		}
		for _, entry := range entries {
			got = append(got, entry.Name())
		}
		if want = append(want, "files", "readme.txt"); !slices.Equal(got, want) {
			t.Errorf("the folder has %v, not %v", got, want)
		}
	}
	// Only what has no manifest is half a backup. One that nobody can read may be good, and its fault another one.
	write(t, filepath.Join(p.Folder, "2027-02-26T02-30-00Z", manifestName), "{")
	write(t, filepath.Join(p.Folder, "2027-02-27T02-30-00Z", manifestName, "x"), "")
	if err := p.removeHalves(t.Context()); err != nil {
		t.Error(err)
	}
	look("2027-02-26T02-30-00Z", "2027-02-27T02-30-00Z")
	for _, name := range []string{"2027-02-26T02-30-00Z", "2027-02-27T02-30-00Z"} {
		if err := os.RemoveAll(filepath.Join(p.Folder, name)); err != nil {
			t.Fatal(err)
		}
	}
	write(t, filepath.Join(p.Folder, "2027-02-28T02-30-00Z", "database.dump"), "half")
	// The space is free again also if no backup succeeds.
	files := p.Files
	p.Files = filepath.Join(files, "missing")
	if err := run(noon); err == nil || !strings.Contains(err.Error(), "the files of the server cannot be read") {
		t.Errorf("without the files: %v", err)
	}
	look()
	if got := databases(t, conn, "regular"); len(got) != 1 {
		t.Errorf("databases %v are left", got)
	}
	p.Files = files
	if err := run(noon); err != nil {
		t.Fatal(err)
	}
	look("2027-03-01T12-00-00Z")
	root, err := p.open()
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	b, err := choose(root, noon, "latest")
	if err != nil || !slices.Equal(b.Missing, []string{lost}) || len(b.Files) != 1 {
		t.Errorf("%+v %v", b, err)
	}
	if left, _ := os.ReadDir(filepath.Join(p.Folder, "files", "01", "98")); len(left) != 1 {
		t.Errorf("files %v", left)
	}
	noted := func() string {
		return ask[string](t, conn, "select concat_ws(' ', to_char(last_backup_at at time zone 'UTC', 'DD HH24'), last_backup_bytes, to_char(last_trial_at at time zone 'UTC', 'DD HH24')) from auth.instance_settings")
	}
	if want := fmt.Sprintf("01 12 %d 01 12", b.Dump.Bytes+int64(len(content))); noted() != want {
		t.Errorf("noted %q, not %q", noted(), want)
	}

	// The next night copies no file again, and tries nothing out.
	stored := filepath.Join(p.Folder, "files", "01", "98", kept)
	before, _ := os.Stat(stored)
	if err := run(noon.Add(day)); err != nil {
		t.Fatal(err)
	}
	if after, err := os.Stat(stored); err != nil || !after.ModTime().Equal(before.ModTime()) {
		t.Errorf("the file was stored again, %v", err)
	}
	if !strings.HasPrefix(noted(), "02 12") || !strings.HasSuffix(noted(), "01 12") {
		t.Errorf("noted %q", noted())
	}

	// A week later the trial is due, and finds what somebody has damaged on purpose. The old state stays in the database.
	// Old backups go as always, but the last one that could be restored stays.
	write(t, stored, strings.ToUpper(content))
	for n := range time.Duration(2) {
		if err := run(noon.Add((7 + n) * day)); err == nil || !strings.Contains(err.Error(), kept+" is damaged or was changed") {
			t.Errorf("a damaged file: %v", err)
		}
	}
	look("2027-03-01T12-00-00Z", "2027-03-08T12-00-00Z", "2027-03-09T12-00-00Z")
	if !strings.HasPrefix(noted(), "09 12") || !strings.HasSuffix(noted(), "01 12") {
		t.Errorf("noted %q", noted())
	}
	// As the message says: without the damaged one it is copied again, and the trial succeeds.
	if err := os.Remove(stored); err != nil {
		t.Fatal(err)
	}
	if err := run(noon.Add(9 * day)); err != nil || !strings.HasSuffix(noted(), "10 12") {
		t.Errorf("afterwards: %v, noted %q", err, noted())
	}
	look("2027-03-09T12-00-00Z", "2027-03-10T12-00-00Z")
	// A trial in the future, from a wrong clock, is none.
	if _, err := conn.Exec(t.Context(), "update auth.instance_settings set last_trial_at = '2030-01-01'"); err != nil {
		t.Fatal(err)
	}
	// A file that no backup names any more goes too.
	if _, err := conn.Exec(t.Context(), "delete from files"); err != nil {
		t.Fatal(err)
	}
	for n := range time.Duration(2) {
		if err := run(noon.Add((10 + n) * day)); err != nil {
			t.Fatal(err)
		}
	}
	if !strings.HasSuffix(noted(), "11 12") {
		t.Errorf("noted %q", noted())
	}
	if _, err := os.Stat(stored); err == nil {
		t.Error("a file without a backup is still there")
	}
	if got := databases(t, conn, "regular"); len(got) != 1 {
		t.Errorf("databases %v are left", got)
	}

	// Nobody else gets the database before this one is done.
	waits, opened := make(chan bool, 1), make(chan error, 1)
	go func() {
		next, err := db.OpenOwner(t.Context(), p.Owner.Address("regular"), func() { waits <- true })
		if err == nil {
			next.Close()
		}
		opened <- err
	}()
	select {
	case <-waits:
		p.Owner.Close()
		if err := <-opened; err != nil {
			t.Error(err)
		}
	case err := <-opened:
		t.Errorf("two have the database at once, %v", err)
	}
}

type full struct{}

func (full) Write([]byte) (int, error) { return 0, errors.New("no space left on device") }

// A backup says why it fails. A file that the server cannot read does not end it.
func TestReasons(t *testing.T) {
	dbtest.Tools(t)
	p, conn := installation(t, dbtest.Empty(t, "reasons"))
	if err := p.tool(t.Context(), "pg_dump", "reasons", nil, full{}, "--format=custom"); err == nil || !strings.HasPrefix(err.Error(), "no space left on device; pg_dump: ") {
		t.Errorf("a full disk: %v", err)
	}
	upload(t, p, conn, lost, false)
	if err := os.MkdirAll(filepath.Join(p.Files, "01", "98", lost), 0o700); err != nil { // reading a folder fails, as on a bad disk
		t.Fatal(err)
	}
	if b, err := p.Make(t.Context(), noon); err != nil || !slices.Equal(b.Missing, []string{lost}) || len(b.Files) != 1 {
		t.Errorf("a file that cannot be read: %v, missing %v, files %v", err, b.Missing, b.Files)
	}
	fails := func(what, want string) {
		t.Helper()
		if _, err := p.Make(t.Context(), noon); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", what, err)
		}
		if left, err := filepath.Glob(filepath.Join(p.Folder, "2027*")); err != nil || len(left) != 0 {
			t.Errorf("%s: %v is left, %v", what, left, err)
		}
	}
	p.Folder = t.TempDir()
	if err := os.MkdirAll(filepath.Join(p.Folder, "files", "01", "98", kept+".part"), 0o700); err != nil {
		t.Fatal(err)
	}
	fails("a file that cannot be written", kept+".part")
	t.Setenv("DBTEST_HALF", "1")
	fails("half a dump", "the dump cannot be read")
}

// Docker makes a folder that is missing for root.
func TestFolderOfSomebodyElse(t *testing.T) {
	folder := filepath.Join(t.TempDir(), "backups")
	if err := os.Mkdir(folder, 0o500); err != nil {
		t.Fatal(err)
	}
	if file, err := os.Create(filepath.Join(folder, "x")); err == nil {
		_ = file.Close()
		t.Skip("this user may write everywhere")
	}
	if _, err := (Place{Folder: folder}).Make(t.Context(), noon); err == nil || !strings.Contains(err.Error(), "sudo install -d -o 10001 -m 700 backups") {
		t.Errorf("%v", err)
	}
}

// The trial of an encrypted backup, and of dumps that were damaged in different ways.
func TestTryFindsDamage(t *testing.T) {
	dbtest.Tools(t)
	p, conn := installation(t, dbtest.Empty(t, "tries"))
	key, err := age.GenerateHybridIdentity()
	if err != nil {
		t.Fatal(err)
	}
	for i, publicKey := range []string{"", key.Recipient().String()} {
		p.PublicKey = publicKey
		b, err := p.Make(t.Context(), noon.Add(time.Duration(i)*time.Hour))
		if err != nil {
			t.Fatal(err)
		}
		if err := p.Try(t.Context(), b); err != nil {
			t.Errorf("a good one: %v", err)
		}
		more := b
		more.Rows = maps.Clone(b.Rows)
		more.Rows["public.workspaces"] = 5
		if err := p.Try(t.Context(), more); err == nil || !strings.Contains(err.Error(), "public.workspaces has 1 rows instead of 5") {
			t.Errorf("rows are missing: %v", err)
		}
		name := filepath.Join(p.Folder, filepath.FromSlash(b.Dump.Path))
		text, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		text[len(text)/2] ^= 1
		write(t, name, string(text))
		if err := p.Try(t.Context(), b); err == nil || !strings.Contains(err.Error(), b.Dump.Path+" is damaged or was changed") {
			t.Errorf("a damaged dump: %v", err)
		}
		text = text[:len(text)/2]
		write(t, name, string(text))
		b.Dump.SHA256 = fmt.Sprintf("%x", sha256.Sum256(text)) // whoever changed it changed the checksum too
		if err := p.Try(t.Context(), b); err == nil || !strings.Contains(err.Error(), "the dump cannot be loaded") {
			t.Errorf("a damaged dump with its checksum: %v", err)
		}
		if got := databases(t, conn, "tries"); len(got) != 1 {
			t.Errorf("databases %v are left", got)
		}
	}
}

// With an S3 storage a backup has only the database, and says so.
func TestFilesInS3(t *testing.T) {
	dbtest.Tools(t)
	p, conn := installation(t, dbtest.Empty(t, "in_s3"))
	folder := p.Files
	if _, err := p.Make(t.Context(), noon); err != nil {
		t.Fatal(err)
	}
	p.Files = ""
	b, err := p.Make(t.Context(), noon.Add(time.Hour))
	if err != nil || !b.InS3 || len(b.Files)+len(b.Missing) > 0 {
		t.Fatalf("%v, %+v", err, b.manifest)
	}
	_ = conn.Close(t.Context())
	var out strings.Builder
	if err := p.Restore(t.Context(), noon.Add(2*time.Hour), noon.Format(form), true, nil, &out); err == nil || !strings.Contains(err.Error(), "nothing was changed. Take TASKPRO_FILES=s3 out") {
		t.Errorf("a backup with files, into S3: %v", err)
	}
	if err := p.Restore(t.Context(), noon.Add(2*time.Hour), "latest", true, nil, &out); err != nil || strings.Contains(out.String(), "S3") {
		t.Errorf("from S3 to S3: %v %s", err, &out)
	}
	p.Files = folder
	if err := p.Restore(t.Context(), noon.Add(3*time.Hour), "latest", true, nil, &out); err != nil || !strings.Contains(out.String(), "Set TASKPRO_FILES=s3 again") {
		t.Errorf("from S3 to a folder: %v %s", err, &out)
	}
}
