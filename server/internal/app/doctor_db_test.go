package app

import (
	"bufio"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"fmt"
	"io"
	"math/big"
	"net"
	nethttp "net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/KevinPanchal2444/taskpro/server/internal/crypto"
	"github.com/KevinPanchal2444/taskpro/server/internal/db"
	"github.com/KevinPanchal2444/taskpro/server/internal/db/dbtest"
	"github.com/KevinPanchal2444/taskpro/server/internal/storage"
)

// certificateFiles makes a certificate that signs itself, for 127.0.0.1 or for names, and adds it to authorities.
func certificateFiles(t *testing.T, from, to time.Time, names ...string) (certificate, key string) {
	t.Helper()
	private, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	template := &x509.Certificate{SerialNumber: big.NewInt(1), DNSNames: names, NotBefore: from, NotAfter: to}
	if names == nil {
		template.IPAddresses = []net.IP{net.IPv4(127, 0, 0, 1)}
	}
	content, err := x509.CreateCertificate(rand.Reader, template, template, private.Public(), private)
	if err != nil {
		t.Fatal(err)
	}
	secret, err := x509.MarshalPKCS8PrivateKey(private)
	if err != nil {
		t.Fatal(err)
	}
	public := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: content})
	authorities.AppendCertsFromPEM(public)
	return file(t, string(public)), file(t, string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: secret})))
}

// mailServer accepts one password.
func mailServer(t *testing.T, password string) (address string) {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { listener.Close() })
	right := "AUTH PLAIN " + base64.StdEncoding.EncodeToString([]byte("\x00tasks\x00"+password))
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			go func() {
				defer conn.Close()
				fmt.Fprint(conn, "220 ready\r\n")
				for lines := bufio.NewScanner(conn); lines.Scan(); {
					switch line := lines.Text(); {
					case strings.HasPrefix(line, "EHLO"):
						fmt.Fprint(conn, "250-hello\r\n250 AUTH PLAIN\r\n")
					case strings.HasPrefix(line, "AUTH") && line != right:
						fmt.Fprint(conn, "535 5.7.8 no: "+line+"\r\n")
					case strings.HasPrefix(line, "AUTH"):
						fmt.Fprint(conn, "235 welcome\r\n")
					default:
						fmt.Fprint(conn, "250 fine\r\n")
					}
				}
			}()
		}
	}()
	return listener.Addr().String()
}

func freeAddress(t *testing.T) string {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	return listener.Addr().String()
}

// A whole installation with a database that writes to the disk. Every check says ok, and then fails for its own reason.
func TestDoctor(t *testing.T) {
	if testing.Short() {
		t.Skip("needs a database")
	}
	defer func(plain, encrypted, tls, files string, trusted *x509.CertPool) {
		plainAddress, encryptedAddress, tlsFolder, filesFolder, authorities = plain, encrypted, tls, files, trusted
	}(plainAddress, encryptedAddress, tlsFolder, filesFolder, authorities)
	tlsFolder, filesFolder, authorities = t.TempDir(), t.TempDir(), x509.NewCertPool()

	const password = "MARKED-word"
	admin := dbtest.Lasting(t).New(t, "doctor", db.Migrations())
	u, err := url.Parse(admin)
	if err != nil {
		t.Fatal(err)
	}
	u.User = url.UserPassword("taskpro_owner", "test")
	owner := "TASKPRO_DB_OWNER=" + u.String()
	u.User = nil
	day := 24 * time.Hour
	now := time.Now()
	// with makes the settings of an installation. Later ones count, as in the environment of a program.
	with := func(certificate, secret string, more ...string) []string {
		return slices.Clip(append(needed("TASKPRO_DB="+u.String(), "TASKPRO_URL=https://"+encryptedAddress, "TASKPRO_TLS=files", "TASKPRO_TLS_CERT="+certificate, "TASKPRO_TLS_KEY="+secret,
			"TASKPRO_SMTP_URL=smtp://tasks:"+password+"@"+mailServer(t, password), "TASKPRO_MAIL_FROM=tasks@example.com"), more...))
	}
	encryptedAddress = freeAddress(t)
	certificate, secret := certificateFiles(t, now.Add(-day), now.Add(90*day))
	env := with(certificate, secret)
	if err := Migrate(t.Context(), append(env, owner), io.Discard); err != nil {
		t.Fatal(err)
	}
	plainAddress = serve(t, env)()

	expired, expiredKey := certificateFiles(t, now.Add(-9*day), now.Add(-2*day))
	healthy := encryptedAddress
	encryptedAddress = freeAddress(t)
	envExpired := with(expired, expiredKey)
	serve(t, envExpired)()
	encryptedAddress = freeAddress(t)
	envNamed := with(certificate, secret)
	serve(t, append(envNamed, "TASKPRO_URL=https://other.example.com"))()
	encryptedAddress = healthy
	soon, soonKey := certificateFiles(t, now.Add(-day), now.Add(5*day))
	early, earlyKey := certificateFiles(t, now.Add(day), now.Add(50*day))
	foreign, foreignKey := certificateFiles(t, now.Add(-day), now.Add(50*day), "other.example.com")
	stranger := httptest.NewTLSServer(nethttp.HandlerFunc(func(w nethttp.ResponseWriter, _ *nethttp.Request) { fmt.Fprintln(w, "ok") }))
	defer stranger.Close()
	authorities.AddCert(stranger.Certificate())

	conn := dbtest.Connect(t, admin)
	run := func(sql string, args ...any) {
		t.Helper()
		if _, err := conn.Exec(t.Context(), sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	settings, _, err := Load(env)
	if err != nil {
		t.Fatal(err)
	}
	hidden := []string{password, key, "/setup#", base64.StdEncoding.EncodeToString([]byte("\x00tasks\x00" + password))}
	for _, purpose := range []crypto.Purpose{crypto.DatabaseApp, crypto.DatabaseAuth, crypto.DatabaseWorker} {
		word, err := crypto.Password([]byte(settings.SecretKey.Reveal()), purpose)
		if err != nil {
			t.Fatal(err)
		}
		hidden = append(hidden, word)
	}
	doctor := func(only string, env []string) (string, error) {
		t.Helper()
		var out strings.Builder
		err := Doctor(t.Context(), env, only, &out)
		for _, word := range hidden {
			if strings.Contains(out.String()+fmt.Sprint(err), word) {
				t.Errorf("a secret is on the screen:\n%s%v", &out, err)
			}
		}
		return out.String(), err
	}

	if out, err := doctor("backup", env); err != nil || !strings.HasPrefix(out, "warn  Backup          There is none yet") {
		t.Errorf("before the set-up: %v\n%s", err, out)
	}
	run("update auth.instance_settings set setup_completed_at = now(), last_backup_at = now() - interval '7 hours 1 minute', last_backup_bytes = 412000000, last_trial_at = now() - interval '3 days'")
	out, _ := doctor("", env)
	files := `ok    Files           \d+ [GM]B free of \d+ [GM]B\n`
	if _, _, err := storage.Space(filesFolder); err != nil { // not on Linux
		files = `FAIL  Files           .*\n +→ .*\n`
	}
	if want := `^ok    Database        PostgreSQL 18\.\d+, schema \d{4}, answers in \d+\.\d ms
ok    Rights          The server's roles have exactly the planned rights
ok    Address         https://127\.0\.0\.1:\d+ answers
ok    Certificate     Valid until \d+ \w+ \d{4}
ok    Mail            127\.0\.0\.1:\d+ accepts the password
` + files + `(ok  |warn)  Disk            100 confirmed writes took \d+\.\d s.*
(?: +→ .*\n)?ok    Backup          Last one 7 hours ago, 412 MB; tried out 3 days ago\. Copy it to another machine every day, too
$`; !regexp.MustCompile(want).MatchString(out) {
		t.Errorf("a healthy installation:\n%s", out)
	}
	s3 := append(env, "TASKPRO_FILES=s3", "TASKPRO_S3_ENDPOINT=http://127.0.0.1:1", "TASKPRO_S3_BUCKET=tasks", "TASKPRO_S3_ACCESS_KEY=tasks", "TASKPRO_S3_SECRET_KEY="+password)
	if out, err := doctor("files", s3); err == nil || !strings.HasPrefix(out, "FAIL  Files           The bucket tasks at 127.0.0.1:1 cannot be used: ") {
		t.Errorf("a storage that does not answer: %v\n%s", err, out)
	}
	if _, err := doctor("nonsense", env); err == nil || !strings.Contains(err.Error(), "Expected one of: database, rights,") {
		t.Errorf("a check that does not exist: %v", err)
	}

	noDatabase := append(env, "TASKPRO_DB=postgres://127.0.0.1:1/taskpro")
	for _, c := range []struct {
		name, only string
		before     func()
		env        []string
		want       string
	}{
		{"no database", "database", nil, noDatabase, "FAIL  Database        the database does not answer"},
		{"no database, rights", "rights", nil, noDatabase, "FAIL  Rights          Not checked"},
		{"no database, disk", "disk", nil, noDatabase, "FAIL  Disk            Not checked"},
		{"no database, backup", "backup", nil, noDatabase, "FAIL  Backup          Not checked"},
		{"no database, mail", "mail", nil, noDatabase, "ok    Mail "},
		{"another key", "database", nil, append(env, "TASKPRO_SECRET_KEY="+base64.StdEncoding.EncodeToString(make([]byte, 32))), "FAIL  Database        the database is not prepared for this secret key"},
		{"a right too much", "rights", func() { run("grant select on auth.users to taskpro_app") }, env, "FAIL  Rights          1 differences from the planned rights, too much (+) or missing (-): + table auth.users: taskpro_app select\n"},
		{"a missing right", "rights", func() { run("revoke select on auth.users from taskpro_app; revoke select on people from taskpro_app") }, env, "- view public.people: taskpro_app select\n"},
		{"a role of another tool", "rights", func() {
			run("grant select on people to taskpro_app; create role grafana login; grant select on tasks to grafana")
		}, env, "ok    Rights "},
		{"closed port", "address", nil, append(env, "TASKPRO_URL=https://127.0.0.1:1"), "The server runs, but not under this address"},
		{"somebody else", "address", nil, append(env, "TASKPRO_URL="+stranger.URL), "something else than Taskpro answers, with status 200"},
		{"another name in the server", "address", nil, envNamed, "the server is asked for another name"},
		{"expired, address", "address", nil, envExpired, "certificate has expired"},
		{"expired", "certificate", nil, envExpired, "FAIL  Certificate     It ended on "},
		{"ends soon", "certificate", nil, with(soon, soonKey), "warn  Certificate     It ends soon"},
		{"too early", "certificate", nil, with(early, earlyKey), "FAIL  Certificate     It begins only on "},
		{"another name", "certificate", nil, with(foreign, foreignKey), "FAIL  Certificate     It is not for 127.0.0.1"},
		{"another key file", "certificate", nil, with(certificate, soonKey), "FAIL  Certificate     tls: private key does not match"},
		{"not fetched yet", "certificate", nil, append(env, "TASKPRO_TLS=auto"), "FAIL  Certificate     There is none yet"},
		{"this computer only", "certificate", nil, append(env, "TASKPRO_URL=http://localhost", "TASKPRO_TLS=auto"), "ok    Certificate     Nothing is encrypted"},
		{"wrong mail password", "mail", nil, append(env, "TASKPRO_SMTP_URL=smtp://tasks:other@"+mailServer(t, password)), "refuses the password (535 5.7.8)\n"},
		{"mail port closed", "mail", nil, append(env, "TASKPRO_SMTP_URL=smtp://127.0.0.1:1"), "FAIL  Mail            no connection to 127.0.0.1:1"},
		{"no mail server", "mail", nil, append(env, "TASKPRO_SMTP_URL="), "warn  Mail            There is no mail server"},
		{"old backup", "backup", func() { run("update auth.instance_settings set last_backup_at = now() - interval '3 days'") }, env, "FAIL  Backup          Last one 3 days ago"},
		{"backup in the future", "backup", func() { run("update auth.instance_settings set last_backup_at = '2100-01-02'") }, env, "FAIL  Backup          The last one lies in the future, on 2 January 2100\n"},
		{"old trial", "backup", func() {
			run("update auth.instance_settings set last_backup_at = now(), last_trial_at = now() - interval '10 days'")
		}, env, "warn  Backup          Last one 0 hours ago, 412 MB; tried out 10 days ago\n"},
		{"files are missing", "backup", func() {
			run("update auth.instance_settings set last_backup_missing = 2, last_trial_at = now()")
		}, env, "warn  Backup          Last one 0 hours ago, 412 MB; tried out 0 hours ago. It is without 2 files that the server has lost or cannot read\n"},
		{"no trial yet", "backup", func() { run("update auth.instance_settings set last_trial_at = null, last_backup_missing = 0") }, env, "ok    Backup          Last one 0 hours ago, 412 MB; never tried out."},
		{"never a trial", "backup", func() {
			run("update auth.instance_settings set setup_completed_at = now() - interval '10 days', last_trial_at = '2100-01-02'")
		}, env, "warn  Backup          Last one 0 hours ago, 412 MB; never tried out\n"},
		{"no backup", "backup", func() { run("update auth.instance_settings set last_backup_at = null") }, env, "FAIL  Backup          There is none\n"},
		{"another authority", "address", func() { authorities = x509.NewCertPool() }, env, "warn  Address "},
		{"no server", "address", func() { plainAddress = "127.0.0.1:1" }, append(env, "TASKPRO_URL=https://127.0.0.1:1"), "→ The server does not run"},
	} {
		if c.before != nil {
			c.before()
		}
		out, err := doctor(c.only, c.env)
		if !strings.Contains(out, c.want) || (err != nil) != strings.HasPrefix(out, wrong) || strings.HasPrefix(out, well) == strings.Contains(out, "→ ") {
			t.Errorf("%s: %v\n%s", c.name, err, out)
		}
	}
}

// The database of the other tests does not wait for the disk.
func TestDoctorWithoutConfirmedWrites(t *testing.T) {
	env, owner, _ := emptyDatabase(t, "doctor_quick")
	var out strings.Builder
	if err := Doctor(t.Context(), env, "database", &out); err == nil || !strings.Contains(out.String(), "run `taskpro migrate`") {
		t.Errorf("before the first start: %v\n%s", err, &out)
	}
	if err := Migrate(t.Context(), append(env, owner), io.Discard); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	if err := Doctor(t.Context(), env, "disk", &out); err == nil || !strings.HasPrefix(out.String(), "FAIL  Disk            The database confirms changes before") {
		t.Errorf("%v\n%s", err, &out)
	}
	out.Reset()
	if err := Doctor(t.Context(), env, "backup", &out); err != nil || !strings.Contains(out.String(), "There is none yet") { // the server has never run
		t.Errorf("%v\n%s", err, &out)
	}
}

func TestJudgeSpace(t *testing.T) {
	for _, c := range []struct {
		free, size uint64
		state      string
	}{{31e9, 50e9, well}, {8e9, 50e9, well}, {7e9, 50e9, warning}, {999e6, 5e9, wrong}, {0, 0, wrong}} {
		if found := judgeSpace(c.free, c.size); found.state != c.state {
			t.Errorf("%d of %d: %v", c.free, c.size, found)
		}
	}
}
