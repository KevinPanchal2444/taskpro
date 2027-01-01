package app

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"filippo.io/age"
)

var key = base64.StdEncoding.EncodeToString([]byte("0123456789abcdef0123456789abcdef"))

// needed are the settings without which nothing starts.
func needed(more ...string) []string {
	return append([]string{"TASKPRO_URL=https://tasks.example.com", "TASKPRO_SECRET_KEY=" + key, "TASKPRO_DB=postgres://db:5432/taskpro", "PATH=/bin"}, more...)
}

func file(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "value")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestDefaults(t *testing.T) {
	s, warnings, err := Load(needed())
	if err != nil || warnings != nil {
		t.Fatal(err, warnings)
	}
	if s.URL != "https://tasks.example.com" || len(s.SecretKey.Reveal()) != 32 || s.TLS != "auto" || s.BackupAt != 150*time.Minute ||
		s.BackupDays != 14 || s.BackupMonths != 6 || s.LogLevel != 0 || s.MaxFile != 50e6 || s.Role != "all" || s.SMTPURL.Reveal() != "" {
		t.Errorf("%+v", s)
	}
}

var (
	publicKey = func() string {
		key, err := age.GenerateHybridIdentity()
		if err != nil {
			panic(err)
		}
		return key.Recipient().String()
	}()
	mistyped = publicKey[:500] + map[bool]string{true: "p", false: "q"}[publicKey[500] == 'q'] + publicKey[501:]
)

func TestRightValues(t *testing.T) {
	path := file(t, "x")
	s, _, err := Load([]string{
		"TASKPRO_URL=http://LOCALHOST:8080/", "TASKPRO_SECRET_KEY=" + key, "TASKPRO_DB=postgres://db/taskpro?sslmode=disable",
		"TASKPRO_TLS=files", "TASKPRO_TLS_CERT=" + path, "TASKPRO_TLS_KEY=" + path, "TASKPRO_ACME_EMAIL=admin@example.com",
		"TASKPRO_TRUSTED_PROXIES=10.1.2.3/8, fd00::/8, fd00::1", "TASKPRO_SMTP_URL=smtps://name:p%40ss@mail.example.com:465",
		"TASKPRO_MAIL_FROM=Tasks <tasks@example.com>", "TASKPRO_BACKUP_AT=23:59", "TASKPRO_BACKUP_KEEP=7d,0m",
		"TASKPRO_BACKUP_KEY=" + publicKey, "TASKPRO_MAX_FILE_MB=200", "TASKPRO_FILES=s3", "TASKPRO_S3_ENDPOINT=https://s3.example.com:9000/",
		"TASKPRO_S3_BUCKET=tasks.files", "TASKPRO_S3_REGION=eu-central-1", "TASKPRO_S3_ACCESS_KEY=name", "TASKPRO_S3_SECRET_KEY=word", "TASKPRO_METRICS_ADDR=:9464", "TASKPRO_ALLOW_PRIVATE_NETS=192.168.7.8, fd00::/8", "TASKPRO_LOG_LEVEL=debug", "TASKPRO_ROLE=worker",
	})
	if err != nil {
		t.Fatal(err)
	}
	if s.URL != "http://localhost:8080" || fmt.Sprint(s.TrustedProxies) != "[10.0.0.0/8 fd00::/8 fd00::1/128]" || s.TLSCert != path || s.TLSKey != path ||
		s.DB != "postgres://db/taskpro?sslmode=disable" || s.ACMEEmail != "admin@example.com" || s.MailFrom != "Tasks <tasks@example.com>" ||
		s.BackupKey != publicKey || s.BackupMonths != 0 || s.BackupAt != 23*time.Hour+59*time.Minute || s.TLS != "files" ||
		s.BackupDays != 7 || s.Role != "worker" || s.MetricsAddr != ":9464" || s.MaxFile != 200e6 || s.Files != "s3" ||
		s.S3Endpoint.String() != "https://s3.example.com:9000" || s.S3Bucket != "tasks.files" || s.S3Region != "eu-central-1" || s.S3AccessKey.Reveal() != "name" || s.S3SecretKey.Reveal() != "word" || s.LogLevel != -4 {
		t.Errorf("%+v", s)
	}
}

func TestMissing(t *testing.T) {
	needs := map[string][]string{ // what makes the setting necessary
		"TASKPRO_URL": nil, "TASKPRO_SECRET_KEY": nil, "TASKPRO_DB": nil,
		"TASKPRO_TLS_CERT": {"TASKPRO_TLS=files"}, "TASKPRO_TLS_KEY": {"TASKPRO_TLS=files"},
		"TASKPRO_MAIL_FROM":   {"TASKPRO_SMTP_URL=smtps://mail.example.com:465"},
		"TASKPRO_S3_ENDPOINT": {"TASKPRO_FILES=s3"}, "TASKPRO_S3_BUCKET": {"TASKPRO_FILES=s3"},
		"TASKPRO_S3_ACCESS_KEY": {"TASKPRO_FILES=s3"}, "TASKPRO_S3_SECRET_KEY": {"TASKPRO_FILES=s3"},
	}
	for _, k := range known {
		more, found := needs[k.name]
		if found != (k.required != nil) {
			t.Errorf("%s: needed or not?", k.name)
		}
		if !found {
			continue
		}
		for _, empty := range []string{"", k.name + "="} {
			env := append(needed(more...), empty)
			for i := range env[:3] {
				if strings.HasPrefix(env[i], k.name+"=") {
					env[i] = ""
				}
			}
			if _, _, err := Load(env); err == nil || !strings.Contains(err.Error(), k.name+": missing. Expected: "+k.expected) {
				t.Errorf("%s: %v", k.name, err)
			}
		}
	}
}

func TestWrong(t *testing.T) {
	wrong := map[string][]string{
		"TASKPRO_URL": {"tasks.example.com", "http://tasks.example.com", "ftp://tasks.example.com", "https://", "https://tasks.example.com/MARKED",
			"https://a:MARKED@tasks.example.com", "https://tasks.example.com?MARKED", "https://tasks.example.com:99999", "https://tasks.example.com:", "https://%zzMARKED",
			"https://*.example.com", "https://a.example,b.example", "https://aufgaben.müller.example", "https://tasks.example.com."},
		"TASKPRO_SECRET_KEY": {"MARKED", key[:20] + "MARKED", base64.StdEncoding.EncodeToString(make([]byte, 31)), base64.StdEncoding.EncodeToString(make([]byte, 33))},
		"TASKPRO_DB": {"MARKED", "mysql://db/taskpro", "postgres://db:5432", "postgres://db:5432/", "postgres:///taskpro", "postgres://name:MARKED@db/taskpro",
			"postgres://db/taskpro?password=MARKED", "postgres://db/taskpro?user=MARKED", "postgres://db:MARKED/taskpro", "postgres://db:0/taskpro", "postgres://db:99999/taskpro"},
		"TASKPRO_DB_OWNER":        {"postgres://owner:MARKED@db/taskpro"},
		"TASKPRO_TLS":             {"on", "AUTO", "MARKED"},
		"TASKPRO_TLS_CERT":        {"/nowhere/MARKED", "."},
		"TASKPRO_TLS_KEY":         {"-----BEGIN PRIVATE KEY----- MARKED"},
		"TASKPRO_ACME_EMAIL":      {"MARKED", "Admin <MARKED@example.com>"},
		"TASKPRO_TRUSTED_PROXIES": {"MARKED", "10.0.0.0/33", "10.0.0.0/8,,", "10.0.0.0/8 10.1.0.0/16", "::ffff:10.0.0.0/104", "::ffff:10.0.0.1", "fe80::1%eth0"},
		"TASKPRO_SMTP_URL": {"mail.example.com:465", "http://name:MARKED@mail.example.com:465", "smtps://name:MARKED@mail.example.com?tls=off",
			"smtp://name:MARKED@mail.example.com:587?tls=off", "smtp://mail.example.com?tls=MARKED", "smtps://MARKED@mail.example.com", "smtps://name:MARKED%@mail.example.com:465", "smtps://name:p#MARKED@mail.example.com:465", "smtps://name:MARKED@mail.example.com:465/x"},
		"TASKPRO_MAIL_FROM":          {"MARKED"},
		"TASKPRO_BACKUP_AT":          {"24:00", "2:30", "02:60", "MARKED"},
		"TASKPRO_BACKUP_KEEP":        {"14", "0d,6m", "6m,14d", "MARKED"},
		"TASKPRO_BACKUP_KEY":         {"AGE-SECRET-KEY-1MARKED", "age1MARKED", mistyped, "age1ql3z7hjy54pw3hyww5ayyfg7zqgvc7w3j2elw8zmrj2kg5sfn9aqmcac8p"},
		"TASKPRO_FILES":              {"S3", "/data/files", "MARKED"},
		"TASKPRO_S3_ENDPOINT":        {"s3.example.com", "https://MARKED:MARKED@s3.example.com", "https://s3.example.com/MARKED", "https://s3.example.com?MARKED", "ftp://MARKED", "https://"},
		"TASKPRO_S3_BUCKET":          {"ab", "MARKED", "a/b", "-abc"},
		"TASKPRO_S3_REGION":          {"MARKED/x", "eu central"},
		"TASKPRO_S3_ACCESS_KEY":      {"MARKED word"},
		"TASKPRO_S3_SECRET_KEY":      {"MARKED word", "MARKED…"},
		"TASKPRO_MAX_FILE_MB":        {"0", "5001", "50 MB", "MARKED"},
		"TASKPRO_ALLOW_PRIVATE_NETS": {"MARKED", "10.0.0.0/33", "all", "::ffff:10.0.0.1"},
		"TASKPRO_METRICS_ADDR":       {"9464", ":0", ":65536", "MARKED:x"},
		"TASKPRO_LOG_LEVEL":          {"INFO", "MARKED"},
		"TASKPRO_ROLE":               {"both", "MARKED"},
	}
	for _, k := range known {
		if len(wrong[k.name]) == 0 {
			t.Errorf("%s: no wrong value is tried", k.name)
		}
		for _, value := range wrong[k.name] {
			_, _, err := Load(append(needed(), k.name+"="+value))
			if err == nil || !strings.Contains(err.Error(), k.name+": wrong value. Expected: "+k.expected) {
				t.Errorf("%s=%s: %v", k.name, value, err)
			} else if strings.Contains(err.Error(), "MARKED") {
				t.Errorf("%s: the message repeats the value: %v", k.name, err)
			}
		}
		if k.path {
			if _, _, err := Load(needed(k.name + "_FILE=" + file(t, "MARKED"))); err == nil || !strings.Contains(err.Error(), k.name+"_FILE: unknown setting") {
				t.Errorf("%s_FILE: %v", k.name, err)
			}
			continue
		}
		// One value from a file is enough: it goes the same way afterwards.
		_, _, err := Load(needed(k.name+"=", k.name+"_FILE="+file(t, "MARKED word")))
		if err == nil || !strings.Contains(err.Error(), k.name+": wrong value.") || strings.Contains(err.Error(), "MARKED") {
			t.Errorf("%s_FILE: %v", k.name, err)
		}
	}
}

func TestMailServers(t *testing.T) {
	for _, address := range []string{"smtps://name:p%40ss@mail.example.com:465", "smtps://mail.example.com", "smtp://name:word@mail.example.com:587",
		"smtp://relay:25?tls=off", "smtp://name:word@localhost:1025?tls=off"} {
		if s, _, err := Load(needed("TASKPRO_SMTP_URL="+address, "TASKPRO_MAIL_FROM=Tasks <tasks@example.com>")); err != nil || s.SMTPURL.Reveal() != address {
			t.Errorf("%s: %v", address, err)
		}
	}
}

// migrate and backup get the file of the server and one with the owner's address.
func TestSettingsOfTheOwner(t *testing.T) {
	const owner = "TASKPRO_DB_OWNER=postgres://taskpro_owner:p%40ss@db:5432/taskpro"
	// The certificate lies only in the server's container.
	s, _, err := LoadForOwner(needed(owner, "TASKPRO_TLS=files", "TASKPRO_TLS_CERT=/nowhere", "TASKPRO_TLS_KEY=/nowhere", "TASKPRO_LOG_LEVEL=warn"))
	if err != nil || s.DBOwner.Reveal() != strings.TrimPrefix(owner, "TASKPRO_DB_OWNER=") || len(s.SecretKey.Reveal()) != 32 || s.LogLevel != 4 {
		t.Errorf("%+v %v", s, err)
	}
	for _, test := range []struct{ line, want string }{
		{"", "TASKPRO_DB_OWNER: missing"},
		{owner + "\nTASKPRO_SECRET_KEY=MARKED", "TASKPRO_SECRET_KEY: wrong value"},
		{owner + "\nTASKPRO_COLOUR=MARKED", "TASKPRO_COLOUR: unknown"},
		{owner + "\nTASKPRO_BACKUP_KEY=" + mistyped, "TASKPRO_BACKUP_KEY: wrong value"},
		{"TASKPRO_DB_OWNER=postgres://db:5432/taskpro?application_name=MARKED", "TASKPRO_DB_OWNER: wrong value"},
		{"TASKPRO_DB_OWNER=postgres://taskpro_owner@db:5432/MARKED", "TASKPRO_DB_OWNER: wrong value"},
		{"TASKPRO_DB_OWNER=postgres://:MARKED@db:5432/taskpro", "TASKPRO_DB_OWNER: wrong value"},
		{"TASKPRO_DB_OWNER=postgres://taskpro_owner:MARKED@db:5432", "TASKPRO_DB_OWNER: wrong value"},
		{"TASKPRO_DB_OWNER=postgres://taskpro_owner:MARKED/x@db:5432/taskpro", "TASKPRO_DB_OWNER: wrong value"},
	} {
		if _, _, err := LoadForOwner(needed(strings.Split(test.line, "\n")...)); err == nil || !strings.Contains(err.Error(), test.want) || strings.Contains(err.Error(), "MARKED") {
			t.Errorf("%s: %v", test.line, err)
		}
	}
}

func TestAllProblemsAtOnce(t *testing.T) {
	_, _, err := Load([]string{"TASKPRO_SECRET_KEY=short", "TASKPRO_ROLE=x", "TASKPRO_SMTP_URL=x", "TASKPRO_COLOUR=x", "taskpro_other=x"})
	if err == nil {
		t.Fatal("started")
	}
	for _, name := range []string{"TASKPRO_URL: missing", "TASKPRO_SECRET_KEY: wrong", "TASKPRO_DB: missing", "TASKPRO_SMTP_URL: wrong",
		"TASKPRO_MAIL_FROM: missing", "TASKPRO_ROLE: wrong", "TASKPRO_COLOUR: unknown"} {
		if !strings.Contains(err.Error(), name) {
			t.Errorf("%s is not reported", name)
		}
	}
	if n := strings.Count(err.Error(), "\n"); n != 7 {
		t.Errorf("%d problems, not 7: %v", n, err)
	}
}

func TestUsualPort(t *testing.T) {
	for address, want := range map[string]string{"https://Tasks.example.com:443": "https://tasks.example.com", "http://localhost:80/": "http://localhost",
		"https://tasks.example.com:8443": "https://tasks.example.com:8443", "https://[2001:db8::1]:443": "https://[2001:db8::1]",
		"https://[2001:DB8:0:0:0:0:0:1]/": "https://[2001:db8::1]", "https://[2001:0db8::0001]:8443": "https://[2001:db8::1]:8443", "https://xn--mller-kva.example": "https://xn--mller-kva.example"} {
		if s, _, err := Load(needed("TASKPRO_URL=" + address)); err != nil || s.URL != want {
			t.Errorf("%s: %s %v", address, s.URL, err)
		}
	}
}

// The guide shows an address, not a network.
func TestProxyOfTheGuide(t *testing.T) {
	guide, err := os.ReadFile(filepath.FromSlash("../../../docs/admin/en/proxy.md"))
	if err != nil {
		t.Fatal(err)
	}
	line := regexp.MustCompile(`TASKPRO_TRUSTED_PROXIES=(\S+)`).FindSubmatch(guide)
	if line == nil {
		t.Fatal("the guide has no such line")
	}
	if s, _, err := Load(needed("TASKPRO_TLS=off", string(line[0]))); err != nil || fmt.Sprint(s.TrustedProxies) != "["+string(line[1])+"/32]" {
		t.Errorf("%s: %v %v", line[0], s.TrustedProxies, err)
	}
}

// The guides name every setting, none that does not exist, and the checks of doctor as one has to write them.
func TestSettingsOfTheGuides(t *testing.T) {
	pages, err := filepath.Glob(filepath.FromSlash("../../../docs/*/en/*.md"))
	if err != nil || len(pages) == 0 {
		t.Fatal(pages, err)
	}
	described := false
	for _, page := range pages {
		content, err := os.ReadFile(page) // #nosec G304 -- from the repository
		if err != nil {
			t.Fatal(err)
		}
		text := string(content)
		for _, name := range regexp.MustCompile(`TASKPRO_[A-Z0-9_]*[A-Z0-9]`).FindAllString(text, -1) {
			if !slices.ContainsFunc(known, func(k setting) bool { return name == k.name || name == k.name+"_FILE" && !k.path }) {
				t.Errorf("%s names %s, which does not exist", page, name)
			}
		}
		for _, command := range regexp.MustCompile(`taskpro doctor [^`+"`"+`\n]+`).FindAllString(text, -1) {
			check, ok := strings.CutPrefix(command, "taskpro doctor --only ")
			if !ok || !slices.ContainsFunc(doctorChecks, func(c struct {
				name string
				run  func(context.Context, installation) finding
			}) bool {
				return strings.ToLower(c.name) == check
			}) {
				t.Errorf("%s: %q is no command", page, command)
			}
		}
		if filepath.Base(page) == "settings.md" {
			described = true
			for _, k := range known {
				if !strings.Contains(text, "`"+k.name+"`") || !strings.Contains(text, k.standard) {
					t.Errorf("%s does not describe %s, or not what holds without it: %q", page, k.name, k.standard)
				}
			}
		}
	}
	if !described {
		t.Error("there is no page about the settings")
	}
}

// Go would take UTC for a zone that it does not know, and say nothing.
func TestTimeZone(t *testing.T) {
	const owner = "TASKPRO_DB_OWNER=postgres://taskpro_owner:x@db:5432/taskpro"
	for zone, ok := range map[string]bool{"": true, "UTC": true, "Europe/Berlin": true, ":Europe/Berlin": true, "Europe/Berln": false, "CET-1CEST": false, "/nowhere/MARKED": false} {
		_, _, server := Load(needed("TZ=" + zone))
		_, _, others := LoadForOwner(needed("TZ="+zone, owner))
		for _, err := range []error{server, others} {
			if (err == nil) != ok || err != nil && (!strings.Contains(err.Error(), "TZ: wrong value. Expected: a time zone") || strings.Contains(err.Error(), "MARKED")) {
				t.Errorf("TZ=%s: %v", zone, err)
			}
		}
	}
}

// A colon instead of the equals sign: the system then takes everything up to the padding of the key for the name.
func TestSecretInTheName(t *testing.T) {
	for _, end := range []string{"", "="} {
		_, _, err := Load([]string{"TASKPRO_SECRET_KEY:" + key + end})
		if err == nil || strings.Contains(err.Error(), key[:10]) || !strings.Contains(err.Error(), "TASKPRO_SECRET_KEY…: this line is not a setting") {
			t.Error(err)
		}
	}
}

func TestUnknownNames(t *testing.T) {
	for name, nearest := range map[string]string{
		"TASKPRO_SMTP_ULR": "TASKPRO_SMTP_URL", "TASKPRO_SECRETKEY_FILE": "TASKPRO_SECRET_KEY_FILE", "TASKPRO_LOGLEVEL": "TASKPRO_LOG_LEVEL",
		"TASKPRO_COMPLETELY_ELSE": "", "TASKPRO_PUSH_RELAY": "",
	} {
		_, _, err := Load(needed(name + "=MARKED"))
		if err == nil || !strings.Contains(err.Error(), name+": unknown setting") || strings.Contains(err.Error(), "MARKED") {
			t.Errorf("%s: %v", name, err)
		} else if hint := strings.Contains(err.Error(), "Is it meant to be "+nearest+"?"); hint != (nearest != "") {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestFiles(t *testing.T) {
	for _, end := range []string{"", "\n", "\r\n"} {
		s, _, err := Load(needed("TASKPRO_SMTP_URL_FILE="+file(t, "smtps://a:b@mail.example.com:465"+end), "TASKPRO_MAIL_FROM=a@example.com"))
		if err != nil || s.SMTPURL.Reveal() != "smtps://a:b@mail.example.com:465" {
			t.Errorf("end %q: %q %v", end, s.SMTPURL.Reveal(), err)
		}
	}
	for name, test := range map[string]struct{ env, want string }{
		"both":     {"TASKPRO_SECRET_KEY_FILE=" + file(t, key), "TASKPRO_SECRET_KEY and TASKPRO_SECRET_KEY_FILE: both are set"},
		"not here": {"TASKPRO_SMTP_URL_FILE=/nowhere/MARKED", "TASKPRO_SMTP_URL_FILE: the file cannot be read"},
		"asks on":  {"TASKPRO_SMTP_URL_FILE=/nowhere/MARKED", "TASKPRO_MAIL_FROM: missing"},
		"empty":    {"TASKPRO_SMTP_URL_FILE=" + file(t, "\n"), "TASKPRO_SMTP_URL_FILE: the file is empty"},
	} {
		if _, _, err := Load(needed(test.env)); err == nil || !strings.Contains(err.Error(), test.want) || strings.Contains(err.Error(), "MARKED") {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, _, err := Load(needed("TASKPRO_ROLE_FILE=", "TASKPRO_ROLE=web")); err != nil {
		t.Errorf("an empty name of a file counts as not set: %v", err)
	}
}

func TestWarnsAboutPublicFiles(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("rights work differently on Windows")
	}
	path := file(t, "smtps://mail.example.com:465")
	env := needed("TASKPRO_SMTP_URL_FILE="+path, "TASKPRO_MAIL_FROM=a@example.com")
	if _, warnings, err := Load(env); err != nil || len(warnings) != 0 {
		t.Error(warnings, err)
	}
	if err := os.Chmod(path, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, warnings, err := Load(env); err != nil || len(warnings) != 1 || !strings.Contains(warnings[0], "TASKPRO_SMTP_URL_FILE") {
		t.Error(warnings, err)
	}
}

func TestSecretsStayHidden(t *testing.T) {
	s := Settings{SecretKey: Secret{"MARKED"}, SMTPURL: Secret{"MARKED"}}
	asJSON, _ := json.Marshal(s)
	for _, text := range []string{fmt.Sprintf("%v %+v %#v", s, s, s), fmt.Sprintf("%s %q %x %d", s.SMTPURL, s.SMTPURL, s.SMTPURL, s.SMTPURL), string(asJSON)} {
		if strings.Contains(text, "MARKED") || strings.Contains(strings.ToLower(text), "4d41524b") {
			t.Error(text)
		}
	}
}
