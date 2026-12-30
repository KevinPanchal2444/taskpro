package app

import (
	"encoding/base64"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
)

func TestInit(t *testing.T) {
	folder := t.TempDir()
	var out strings.Builder
	if err := Init(folder, "https://Tasks.example.com/", &out); err != nil {
		t.Fatal(err)
	}
	read := func(name string) string {
		content, err := os.ReadFile(filepath.Join(folder, name))
		if err != nil {
			t.Fatal(err)
		}
		return string(content)
	}
	secrets := map[string]bool{}
	for name, pattern := range map[string]string{
		"taskpro.env": `TASKPRO_URL=https://tasks\.example\.com\n(?s:.*)TASKPRO_SECRET_KEY=(.{44})\nTASKPRO_DB=postgres://db:5432/taskpro\n$`,
		"owner.env":   `TASKPRO_DB_OWNER=postgres://taskpro_owner:(\w{26})@db:5432/taskpro\n$`,
		"db.env":      `POSTGRES_PASSWORD=(\w{26})\nOWNER_PASSWORD=(\w{26})\n$`,
	} {
		found := regexp.MustCompile(pattern).FindStringSubmatch(read(name))
		if found == nil {
			t.Fatalf("%s: %s", name, read(name))
		}
		for _, secret := range found[1:] {
			secrets[secret] = true
			if strings.Contains(out.String(), secret) {
				t.Errorf("a secret of %s is on the screen", name)
			}
		}
		if info, err := os.Stat(filepath.Join(folder, name)); err != nil || runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
			t.Errorf("%s: %v %v", name, info.Mode(), err)
		}
	}
	if len(secrets) != 3 { // the key, the owner's password, which stands in two files, and the superuser's
		t.Errorf("%d different secrets", len(secrets))
	}
	if read("compose.yaml") != compose {
		t.Error("compose.yaml is another one")
	}

	// The server accepts what init wrote.
	if _, _, err := Load(strings.Split(regexp.MustCompile(`(?m)^#.*\n`).ReplaceAllString(read("taskpro.env"), ""), "\n")); err != nil {
		t.Error(err)
	}
	if _, _, err := LoadForOwner(strings.Split(read("taskpro.env")+read("owner.env"), "\n")); err != nil {
		t.Error(err)
	}

	before := read("taskpro.env")
	for _, name := range []string{"compose.yaml", "db.env", "owner.env"} {
		if err := os.Remove(filepath.Join(folder, name)); err != nil {
			t.Fatal(err)
		}
	}
	if err := Init(folder, "https://tasks.example.com", &out); err == nil || !strings.Contains(err.Error(), "taskpro.env exists already") {
		t.Errorf("a second time: %v", err)
	}
	if left, _ := os.ReadDir(folder); len(left) != 1 || read("taskpro.env") != before {
		t.Errorf("a second time changed something: %v", left)
	}

	other := t.TempDir()
	if err := Init(filepath.Join(other, "missing"), "https://tasks.example.com", &out); err == nil {
		t.Error("a folder that is not there")
	}
	if err := Init(other, "http://tasks.example.com", &out); err == nil || !strings.Contains(err.Error(), "--url: wrong value") {
		t.Errorf("an address without encryption: %v", err)
	}
	if left, _ := os.ReadDir(other); len(left) != 0 {
		t.Errorf("a refused address left %v", left)
	}

	first, _ := base64.StdEncoding.DecodeString(regexp.MustCompile(`SECRET_KEY=(.*)`).FindStringSubmatch(before)[1])
	if err := Init(other, "https://tasks.example.com", &out); err != nil {
		t.Fatal(err)
	}
	again, _ := os.ReadFile(filepath.Join(other, "taskpro.env"))
	if len(first) != 32 || string(again) == before {
		t.Error("the key is not 32 new bytes")
	}
}

// To try it on one's own computer, for which no authority gives a certificate. A name set later must bring the encryption back.
func TestInitForThisComputer(t *testing.T) {
	folder := t.TempDir()
	if err := Init(folder, "http://localhost", io.Discard); err != nil {
		t.Fatal(err)
	}
	// Without encryption no other computer may come in.
	if written, err := os.ReadFile(filepath.Join(folder, "compose.yaml")); err != nil || !strings.Contains(string(written), `ports: ["127.0.0.1:80:8080"]`) ||
		strings.Contains(string(written), "\n    ports: [\"80:") {
		t.Errorf("the ports are open to others: %v", err)
	}
	content, err := os.ReadFile(filepath.Join(folder, "taskpro.env"))
	if err != nil {
		t.Fatal(err)
	}
	written := regexp.MustCompile(`(?m)^#.*\n`).ReplaceAllString(string(content), "")
	for address, want := range map[string]string{"http://localhost": "off", "https://tasks.example.com": "auto"} {
		settings, _, err := Load(strings.Split(strings.Replace(written, "http://localhost", address, 1), "\n"))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := findCertificates(t.Context(), settings, slog.New(slog.DiscardHandler)); err != nil || settings.TLS != want {
			t.Errorf("%s: %q %v", address, settings.TLS, err)
		}
	}
}
