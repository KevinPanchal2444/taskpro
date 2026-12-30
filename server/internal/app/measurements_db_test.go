package app

import (
	"crypto/x509"
	"io"
	"log/slog"
	"net"
	nethttp "net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/KevinPanchal2444/taskpro/server/internal/db/dbtest"
	"github.com/KevinPanchal2444/taskpro/server/internal/mail"
)

func fetch(t *testing.T, address string) (status int, body string) {
	t.Helper()
	answer, err := nethttp.Get(address)
	if err != nil {
		t.Fatal(err)
	}
	defer answer.Body.Close()
	content, err := io.ReadAll(answer.Body)
	if err != nil {
		t.Fatal(err)
	}
	return answer.StatusCode, string(content)
}

func TestMeasurements(t *testing.T) {
	defer func(encrypted, files string, trusted *x509.CertPool) {
		encryptedAddress, filesFolder, authorities = encrypted, files, trusted
	}(encryptedAddress, filesFolder, authorities)
	encryptedAddress, filesFolder, authorities = "127.0.0.1:0", t.TempDir(), x509.NewCertPool()
	env, owner, admin := emptyDatabase(t, "measurements")
	if err := Migrate(t.Context(), append(env, owner), io.Discard); err != nil {
		t.Fatal(err)
	}
	ends := time.Now().Add(20 * 24 * time.Hour)
	certificate, secret := certificateFiles(t, time.Now(), ends)
	address := freeAddress(t)
	env = slices.Clip(append(env, "TASKPRO_TLS=files", "TASKPRO_TLS_CERT="+certificate, "TASKPRO_TLS_KEY="+secret, "TASKPRO_METRICS_ADDR="+address))
	u, err := url.Parse(admin)
	if err != nil {
		t.Fatal(err)
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	var hanging sync.RWMutex
	go forward(listener, u.Host, &hanging)
	for i := range env {
		env[i] = strings.Replace(env[i], u.Host, listener.Addr().String(), 1)
	}
	plain := serve(t, append(env, "TASKPRO_ROLE=web"))()
	conn := dbtest.Connect(t, admin)
	if _, err := conn.Exec(t.Context(), "update auth.instance_settings set last_backup_at = to_timestamp(1800000000), last_trial_at = to_timestamp(1700000000)"); err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Exec(t.Context(), "insert into river.river_job (kind, queue, state, max_attempts, args, scheduled_at) values ('send_mail', 'now', 'available', 25, $1, now() - interval '10 minutes'), ('later', 'slow', 'scheduled', 25, '{}', now() + interval '1 hour')",
		mail.Job{Mail: mail.Test, ID: uuid.New()}); err != nil {
		t.Fatal(err)
	}
	fetch(t, "http://"+plain+"/healthz")

	measure := func() string {
		t.Helper()
		status, body := fetch(t, "http://"+address+"/metrics")
		if status != 200 {
			t.Fatal(status, body)
		}
		return body
	}
	value := func(body, name string) string {
		_, rest, _ := strings.Cut(body, "\n"+name+" ")
		value, _, _ := strings.Cut(rest, "\n")
		return value
	}
	before := measure()
	for name, want := range map[string]string{
		`taskpro_db_pool_in_use{pool="app"}`: "0", `taskpro_db_pool_max{pool="app"}`: "16", `taskpro_db_pool_max{pool="worker"}`: "10",
		`taskpro_jobs_waiting{queue="now"}`: "1", `taskpro_jobs_waiting{queue="default"}`: "0", `taskpro_jobs_waiting{queue="slow"}`: "1",
		`taskpro_job_oldest_seconds{queue="now"}`: `60\d\..*`, `taskpro_job_oldest_seconds{queue="slow"}`: "0",
		"taskpro_backup_last_success_timestamp": `1\.8e\+09`, "taskpro_backup_missing_files": "0", "taskpro_backup_last_trial_timestamp": `1\.7e\+09`, "taskpro_certificate_expires_timestamp": `1\.\d+e\+09`,
	} {
		if got := value(before, name); !regexp.MustCompile("^" + want + "$").MatchString(got) {
			t.Errorf("%s is %q, not %s", name, got, want)
		}
	}
	// Prometheus gives up after ten seconds, and would then have nothing at all.
	hanging.Lock()
	began := time.Now()
	body := measure()
	took := time.Since(began)
	hanging.Unlock()
	if value(body, "taskpro_certificate_expires_timestamp") == "" || took > 8*time.Second {
		t.Errorf("while the database hangs: %v\n%s", took, body)
	}
	if status, _ := fetch(t, "http://"+address+"/readyz"); status != 404 {
		t.Errorf("the port of the measurements answers more than them: %d", status)
	}

	settings, _, err := Load(append(env, "TASKPRO_ROLE=worker"))
	if err != nil {
		t.Fatal(err)
	}
	parts, err := Open(t.Context(), settings, slog.New(slog.DiscardHandler)) // without a mail server mails fail for good
	if err != nil {
		t.Fatal(err)
	}
	after := before
	for end := time.Now().Add(10 * time.Second); value(after, `taskpro_jobs_waiting{queue="now"}`) != "0" && time.Now().Before(end); time.Sleep(100 * time.Millisecond) {
		after = measure()
	}
	parts.Close()
	after = measure()
	if was, is := value(before, "taskpro_emails_failed_total"), value(after, "taskpro_emails_failed_total"); was == is || is == "" {
		t.Errorf("a mail was given up, but the measurement stays %q", is)
	}

	// The alarms name only what is there.
	alarms, err := os.ReadFile(filepath.FromSlash("../../../deploy/alerts/taskpro.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	names := regexp.MustCompile(`taskpro_\w+`).FindAllString(string(alarms), -1)
	if len(names) < 15 {
		t.Errorf("only %d measurements in the alarms", len(names))
	}
	for _, name := range names {
		onlyLinux := strings.HasPrefix(name, "taskpro_storage_") && runtime.GOOS != "linux"
		if found := strings.Contains(after, "\n"+name+"{") || strings.Contains(after, "\n"+name+" "); !found && !onlyLinux {
			t.Errorf("the alarms use %s, which the server does not have", name)
		}
	}
}

// Without this Docker passes on everybody who comes with IPv6 from one and the same address, and the limits count by address.
func TestVisitorsKeepTheirAddress(t *testing.T) {
	if !strings.Contains(compose, "\n  outside: { enable_ipv6: true }") {
		t.Error("the network outside in compose.yaml has no IPv6")
	}
}

// Nothing but the web app has a port outside, and the measurements are off.
func TestMeasurementsStayInside(t *testing.T) {
	ports := regexp.MustCompile(`(?m)^ *(ports|expose|network_mode):.*$`).FindAllString(compose, -1)
	if len(ports) != 1 || strings.TrimSpace(ports[0]) != `ports: ["80:8080", "443:8443"]` || strings.Contains(compose, "METRICS") {
		t.Errorf("compose.yaml opens %q", ports)
	}
	if settings, _, err := Load(needed()); err != nil || settings.MetricsAddr != "" {
		t.Errorf("without the setting: %q %v", settings.MetricsAddr, err)
	}
}
