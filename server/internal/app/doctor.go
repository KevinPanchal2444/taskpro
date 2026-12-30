package app

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	nethttp "net/http"
	"net/url"
	"strings"
	"time"

	"github.com/KevinPanchal2444/taskpro/server/internal/db"
	"github.com/KevinPanchal2444/taskpro/server/internal/db/gen"
	"github.com/KevinPanchal2444/taskpro/server/internal/jobs"
	"github.com/KevinPanchal2444/taskpro/server/internal/storage"
)

// Tests replace them.
var (
	plainAddress = "127.0.0.1:8080"
	authorities  *x509.CertPool // nil: those of the system
)

const (
	oneCheck    = 30 * time.Second
	oldBackup   = 26 * time.Hour      // one night, and time for a slow one
	oldTrial    = 9 * 24 * time.Hour  // there is one a week, and a failed one is tried again the next night
	tolerance   = 5 * time.Minute     // clocks are corrected by a little all the time
	renewBefore = 14 * 24 * time.Hour // certificates that renew themselves do it 30 days before
)

// finding is the result of one check. advice says what to do next and is empty only if all is well.
type finding struct{ state, text, advice string }

const well, warning, wrong = "ok", "warn", "FAIL"

// installation is what the checks look at. database is nil if it cannot be used, and fault says why.
type installation struct {
	settings Settings
	address  *url.URL
	database *db.DB
	fault    error
}

var doctorChecks = []struct {
	name string
	run  func(context.Context, installation) finding
}{
	{"Database", checkDatabase}, {"Rights", checkRights}, {"Address", checkAddress}, {"Certificate", checkCertificate},
	{"Mail", checkMail}, {"Files", checkFiles}, {"Disk", checkDisk}, {"Backup", checkBackup},
}

// Doctor checks the whole installation, or only the part with a name, and changes nothing. It returns an error if
// something is wrong; a warning is none.
func Doctor(ctx context.Context, env []string, only string, out io.Writer) error {
	settings, warnings, err := Load(env)
	if err != nil {
		return err
	}
	address, err := url.Parse(settings.URL)
	if err != nil {
		return err
	}
	for _, text := range warnings {
		if _, err := fmt.Fprintf(out, "%-6s%-16s%s\n", warning, "Settings", text); err != nil {
			return err
		}
	}
	i := installation{settings: settings, address: address}
	if i.database, i.fault = db.Open(ctx, settings.DB, []byte(settings.SecretKey.Reveal())); i.fault == nil {
		defer i.database.Close()
	}
	var names []string
	done, faults := 0, 0
	for _, check := range doctorChecks {
		name := strings.ToLower(check.name)
		names = append(names, name)
		if only != "" && only != name {
			continue
		}
		limited, cancel := context.WithTimeout(ctx, oneCheck)
		found := check.run(limited, i)
		cancel()
		if ctx.Err() != nil {
			return ctx.Err()
		}
		done++
		if found.state == wrong {
			faults++
		}
		line := fmt.Sprintf("%-6s%-16s%s\n", found.state, check.name, found.text)
		if found.advice != "" {
			line += strings.Repeat(" ", 22) + "→ " + found.advice + "\n"
		}
		if _, err := io.WriteString(out, line); err != nil {
			return err
		}
	}
	if done == 0 {
		return fmt.Errorf("there is no check %q. Expected one of: %s", only, strings.Join(names, ", "))
	}
	if faults > 0 {
		return fmt.Errorf("%d of %d checks failed", faults, done)
	}
	return nil
}

func checkDatabase(ctx context.Context, i installation) finding {
	if i.fault != nil {
		advice := "docker compose up -d prepares the database again. If this stays, docker compose logs migrate says why"
		if errors.Is(i.fault, db.ErrNotThere) {
			advice = "Start it with: docker compose up -d. If it does not run then, docker compose logs db says why"
		}
		return finding{wrong, oneLine(i.fault), advice}
	}
	const advice = "Look at: docker compose logs db"
	start := time.Now()
	if err := i.database.CheckVersion(ctx); err != nil {
		return finding{wrong, oneLine(err), advice}
	}
	took := time.Since(start)
	about, err := aboutDatabase(ctx, i.database)
	if err != nil {
		return finding{wrong, oneLine(err), advice}
	}
	version, _, _ := strings.Cut(about.Version, " ") // Debian adds its own number
	return finding{well, fmt.Sprintf("PostgreSQL %s, schema %04d, answers in %.1f ms", version, about.Schema, float64(took.Microseconds())/1000), ""}
}

func aboutDatabase(ctx context.Context, database *db.DB) (about gen.AboutDatabaseRow, err error) {
	err = database.Work(ctx, func(tx *db.Tx) error {
		about, err = tx.AboutDatabase(ctx)
		return err
	})
	return about, err
}

// withoutDatabase is a fault too, because `doctor --only rights` must not say that all is well.
func withoutDatabase() finding {
	return finding{wrong, "Not checked, because the database cannot be used", "Repair the database first: taskpro doctor --only database"}
}

func checkRights(ctx context.Context, i installation) finding {
	if i.database == nil {
		return withoutDatabase()
	}
	faults, err := i.database.RightsFaults(ctx)
	if err != nil {
		return finding{wrong, oneLine(err), "Look at: docker compose logs db"}
	}
	if len(faults) > 0 {
		return finding{wrong, fmt.Sprintf("%d differences from the planned rights, too much (+) or missing (-): %s", len(faults), strings.Join(faults[:min(len(faults), 3)], "; ")),
			"Somebody has changed the database by hand. Take that back as taskpro_owner, or restore a backup"}
	}
	return finding{well, "The server's roles have exactly the planned rights", ""}
}

func checkAddress(ctx context.Context, i installation) finding {
	runs := Health(ctx, plainAddress)
	const start = "The server does not run. Start it with: docker compose up -d. If it does not run then, docker compose logs server says why"
	if i.address.Hostname() == "localhost" { // inside the container that is another computer
		if runs != nil {
			return finding{wrong, oneLine(runs), start}
		}
		return finding{well, "The server answers. With localhost in TASKPRO_URL it is only for trying it on this computer", ""}
	}
	err := ask(ctx, i.settings.URL)
	_, unknown := errors.AsType[x509.UnknownAuthorityError](err)
	_, certificate := errors.AsType[*tls.CertificateVerificationError](err)
	text := i.settings.URL + ": " + oneLine(err)
	switch {
	case err == nil:
		return finding{well, i.settings.URL + " answers", ""}
	case runs != nil:
		return finding{wrong, text, start}
	case unknown:
		return finding{warning, i.settings.URL + " answers, but this machine does not know the authority of its certificate",
			"Fine for an authority of your own, if every computer and phone trusts it. Otherwise put the certificates of the authority below yours, in the same file"}
	case certificate:
		return finding{wrong, text, "Replace the certificate. With a proxy it is the one of the proxy, otherwise see: taskpro doctor --only certificate"}
	}
	return finding{wrong, text,
		"The server runs, but not under this address. The name must lead to this machine, and ports 80 and 443, or the proxy, must be open. " +
			"If it opens on a phone outside your network, only this machine cannot reach its own address"}
}

// ask opens the address as a browser would. Not /healthz, which also answers under a wrong name.
func ask(ctx context.Context, address string) error {
	request, err := nethttp.NewRequestWithContext(ctx, "GET", address+"/", nil)
	if err != nil {
		return err
	}
	client := nethttp.Client{
		Transport: &nethttp.Transport{DisableKeepAlives: true, TLSClientConfig: &tls.Config{RootCAs: authorities, MinVersion: tls.VersionTLS12}},
		// A redirect leads to the page of somebody else.
		CheckRedirect: func(*nethttp.Request, []*nethttp.Request) error { return nethttp.ErrUseLastResponse },
	}
	answer, err := client.Do(request)
	if outer, ok := errors.AsType[*url.Error](err); ok {
		return outer.Err // the caller names the address
	}
	if err != nil {
		return err
	}
	defer answer.Body.Close()
	if answer.Header.Get("Taskpro-Request-Id") == "" {
		return fmt.Errorf("something else than Taskpro answers, with status %d", answer.StatusCode)
	}
	if answer.StatusCode == nethttp.StatusMisdirectedRequest {
		return errors.New("the server is asked for another name. The proxy must pass on Host, and the server needs a restart after a change of TASKPRO_URL")
	}
	return nil
}

func checkCertificate(_ context.Context, i installation) finding {
	advice := "Replace the files in TASKPRO_TLS_CERT and TASKPRO_TLS_KEY. The server takes new ones within a minute"
	switch i.settings.TLS {
	case "off":
		if i.address.Scheme == "http" { // only localhost
			return finding{well, "Nothing is encrypted. For localhost that is all right", ""}
		}
		return finding{well, "Something in front of the server encrypts (TASKPRO_TLS=off)", ""}
	case "auto":
		advice = "The name in TASKPRO_URL must lead to this machine, and ports 80 and 443 must be open to the internet. docker compose logs server says why it failed; a renewal is tried and logged every day from 21 days before the end"
	}
	certificate, err := readCertificate(i.settings)
	if errors.Is(err, fs.ErrNotExist) {
		return finding{wrong, "There is none yet", advice}
	}
	if err != nil {
		return finding{wrong, oneLine(err), advice}
	}
	until, left := certificate.NotAfter.Format("2 January 2006"), time.Until(certificate.NotAfter)
	switch {
	case left <= 0:
		return finding{wrong, "It ended on " + until, advice}
	case time.Now().Before(certificate.NotBefore):
		return finding{wrong, "It begins only on " + certificate.NotBefore.Format("2 January 2006"), advice + ". Or the clock of this machine is wrong"}
	case certificate.VerifyHostname(i.address.Hostname()) != nil:
		return finding{wrong, "It is not for " + i.address.Hostname(), advice}
	case left < renewBefore:
		return finding{warning, "It ends soon, on " + until, advice}
	}
	return finding{well, "Valid until " + until, ""}
}

func checkMail(ctx context.Context, i installation) finding {
	sender, err := newSender(i.settings, slog.New(slog.DiscardHandler))
	if err != nil {
		return finding{wrong, oneLine(err), "Correct TASKPRO_SMTP_URL and TASKPRO_MAIL_FROM"}
	}
	if sender == nil {
		return finding{warning, "There is no mail server, so nobody gets an invitation or a link for a new password", "Set TASKPRO_SMTP_URL and TASKPRO_MAIL_FROM"}
	}
	if err := sender.Check(ctx); err != nil {
		return finding{wrong, oneLine(err), "Check TASKPRO_SMTP_URL, then run: taskpro doctor --only mail"}
	}
	server, err := url.Parse(i.settings.SMTPURL.Reveal())
	if err != nil {
		return finding{wrong, "TASKPRO_SMTP_URL cannot be read", "Correct TASKPRO_SMTP_URL"}
	}
	text := server.Host + " answers"
	if server.User != nil {
		text = server.Host + " accepts the password"
	}
	if i.database != nil {
		// A mail server can accept the password and refuse the sender.
		if state, err := jobs.ReadMailState(ctx, i.database, sender); err == nil && !state.Works() {
			return finding{warning, text + ", but the last mail did not go out: " + state.LastFault, "Check TASKPRO_MAIL_FROM. The next mail that goes out ends this warning"}
		}
	}
	return finding{well, text, ""}
}

// checkFiles looks at the folder even with S3, because every upload lies there first.
func checkFiles(ctx context.Context, i installation) finding {
	free, size, err := storage.Space(filesFolder)
	found := judgeSpace(free, size)
	if err != nil {
		found = finding{wrong, "The server cannot write into " + filesFolder + ": " + err.Error(), "The folder must be there and belong to user number 10001"}
	}
	if !withS3(i.settings) {
		return found
	}
	var keeps bool
	s3, err := bucket(i.settings)
	if err == nil {
		keeps, err = s3.Try(ctx)
	}
	where := i.settings.S3Bucket + " at " + i.settings.S3Endpoint.Host
	switch {
	case err != nil:
		return finding{wrong, "The bucket " + where + " cannot be used: " + oneLine(err), "Compare the settings TASKPRO_S3_… with those of the storage. The bucket must be there, and the key must read, write, list and delete"}
	case found.state != well:
		return found
	case !keeps:
		return finding{warning, "The bucket " + where + " works, but keeps nothing that is deleted, or does not say so", "Switch versioning on in the storage. Backups do not contain the files, so an older one would miss those that were deleted since"}
	}
	return finding{well, "The bucket " + where + " works and keeps older versions", ""}
}

func judgeSpace(free, size uint64) finding {
	text := fmt.Sprintf("%s free of %s", inWords(free), inWords(size))
	const advice = "Make room on this machine, or give it a larger disk"
	switch {
	case free < leastRoom: // the server then takes no more files
		return finding{wrong, text, advice}
	case float64(free) < 0.15*float64(size): // the same limit as in deploy/alerts
		return finding{warning, text, advice}
	}
	return finding{well, text, ""}
}

func inWords(bytes uint64) string {
	if bytes < 1e9 {
		return fmt.Sprintf("%d MB", bytes/1e6)
	}
	return fmt.Sprintf("%d GB", bytes/1e9)
}

func checkDisk(ctx context.Context, i installation) finding {
	if i.database == nil {
		return withoutDatabase()
	}
	about, err := aboutDatabase(ctx, i.database)
	if err != nil {
		return finding{wrong, oneLine(err), "Look at: docker compose logs db"}
	}
	if !about.Confirms {
		return finding{wrong, "The database confirms changes before they are on the disk. A power cut then loses or damages them", "Switch fsync and synchronous_commit of PostgreSQL on"}
	}
	start := time.Now()
	err = i.database.AuthQuery(ctx, func(q *gen.Queries) error {
		for range 100 {
			if err := q.ConfirmedWrite(ctx); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return finding{wrong, "100 confirmed writes did not succeed: " + oneLine(err), "Look at: docker compose logs db, and at the free space of this machine"}
	}
	took := time.Since(start)
	text := fmt.Sprintf("100 confirmed writes took %.1f s", took.Seconds())
	if took > time.Second/2 {
		return finding{warning, text + ". An SSD needs less than 0.5 s", "Put the volume of the database on an SSD. Until then every change is slow"}
	}
	return finding{well, text, ""}
}

func checkBackup(ctx context.Context, i installation) finding {
	last, err := lastBackup(ctx, i.database)
	if errors.Is(err, errNoDatabase) {
		return withoutDatabase()
	}
	const now = "Make one now with: docker compose run --rm backup backup"
	const advice = "docker compose logs backup says why. " + now
	if err != nil {
		return finding{wrong, oneLine(err), advice}
	}
	if last.at.IsZero() {
		if last.setupAt.IsZero() {
			return finding{warning, "There is none yet, and the set-up is not complete", "The container backup makes one when it starts for the first time. If none comes, docker compose logs backup says why"}
		}
		return finding{wrong, "There is none", advice}
	}
	age := time.Since(last.at)
	if age < -tolerance {
		return finding{wrong, "The last one lies in the future, on " + last.at.Format("2 January 2006"),
			"The clock of this machine was wrong then, or is wrong now. Correct it. " + now}
	}
	text := fmt.Sprintf("Last one %s ago, %s", ago(age), inWords(uint64(max(last.bytes, 0))))
	tried := last.setupAt // the first backup is about as old as the set-up
	if !last.tried.IsZero() && time.Since(last.tried) > -tolerance {
		tried = last.tried
		text += "; tried out " + ago(time.Since(tried)) + " ago"
	} else {
		text += "; never tried out"
	}
	if age > oldBackup {
		return finding{wrong, text, advice}
	}
	if !tried.IsZero() && time.Since(tried) > oldTrial {
		return finding{warning, text, "Every week one is restored for trial, and that has not succeeded. Perhaps the backups cannot be restored: docker compose logs backup says why"}
	}
	if last.missing > 0 {
		return finding{warning, fmt.Sprintf("%s. It is without %d files that the server has lost or cannot read", text, last.missing),
			"docker compose logs backup names them. Put them back from an older backup: it stays as long as they are missing"}
	}
	return finding{well, text + ". Copy it to another machine every day, too", ""}
}

func ago(age time.Duration) string {
	if age < 48*time.Hour {
		return fmt.Sprintf("%d hours", int(age.Hours()))
	}
	return fmt.Sprintf("%d days", int(age.Hours()/24))
}

// oneLine is for faults that others have written over several lines.
func oneLine(err error) string {
	if err == nil {
		return ""
	}
	return strings.Join(strings.Fields(err.Error()), " ")
}
