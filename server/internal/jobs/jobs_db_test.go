package jobs

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	netmail "net/mail"
	"net/textproto"
	"net/url"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/KevinPanchal2444/taskpro/server/internal/crypto"
	"github.com/KevinPanchal2444/taskpro/server/internal/db"
	"github.com/KevinPanchal2444/taskpro/server/internal/db/dbtest"
	"github.com/KevinPanchal2444/taskpro/server/internal/mail"
)

var secretKey = []byte("0123456789abcdef0123456789abcdef")

// With these names set, the test program is a server that only runs jobs, until somebody kills it.
const childDB, childSMTP = "JOBS_TEST_DB", "JOBS_TEST_SMTP"

func TestMain(m *testing.M) {
	if os.Getenv(childDB) == "" {
		dbtest.Main(m)
		return
	}
	database, err := db.Open(context.Background(), os.Getenv(childDB), secretKey)
	if err == nil {
		_, err = Start(context.Background(), database, senderTo(os.Getenv(childSMTP)), secretKey, slog.New(slog.NewJSONHandler(os.Stdout, nil)))
	}
	if err != nil {
		fmt.Println(err)
		os.Exit(1)
	}
	_, _ = io.Copy(io.Discard, os.Stdin) // ends also when the test dies
}

func senderTo(address string) *mail.Sender {
	s, err := mail.NewSender("smtp://"+address, "tasks@example.com", &url.URL{Scheme: "https", Host: "tasks.example.com"})
	if err != nil {
		panic(err)
	}
	return s
}

type received struct{ to, id, body string }

// post is a mail server. It answers what the test wants; "" is silence.
type post struct {
	net.Listener
	mu      sync.Mutex
	answers map[string]string
	mails   []received
	reached chan string // greeting, RCPT, content
}

func (p *post) answer(step, answer string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.answers = map[string]string{step: answer}
}

func (p *post) got() []received {
	p.mu.Lock()
	defer p.mu.Unlock()
	return slices.Clone(p.mails)
}

func newPost(t *testing.T) *post {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	p := &post{Listener: listener, reached: make(chan string, 1000)}
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			go p.talk(conn)
		}
	}()
	return p
}

func (p *post) talk(conn net.Conn) {
	defer func() { _ = conn.Close() }()
	in := bufio.NewReader(conn)
	say := func(step, usual string) bool {
		p.mu.Lock()
		if other, ok := p.answers[step]; ok {
			usual = other
		}
		p.mu.Unlock()
		p.reached <- step
		if usual == "" {
			_, _ = io.Copy(io.Discard, in)
			return false
		}
		_, err := io.WriteString(conn, usual+"\r\n")
		return err == nil
	}
	if !say("greeting", "220 ready") {
		return
	}
	for {
		line, err := in.ReadString('\n')
		if err != nil {
			return
		}
		step, _, _ := strings.Cut(strings.TrimSpace(line), " ")
		usual := "250 fine"
		if step == "DATA" {
			if !say(step, "354 go on") {
				return
			}
			raw, err := io.ReadAll(textproto.NewReader(in).DotReader())
			if err != nil {
				return
			}
			message, err := netmail.ReadMessage(bytes.NewReader(raw))
			if err != nil {
				return
			}
			body, _ := io.ReadAll(message.Body)
			p.mu.Lock()
			p.mails = append(p.mails, received{message.Header.Get("To"), message.Header.Get("Message-Id"),
				message.Header.Get("Subject") + "\n" + strings.ReplaceAll(strings.ReplaceAll(string(body), "=\n", ""), "=3D", "=")})
			p.mu.Unlock()
			step = "content"
		}
		if !say(step, usual) {
			return
		}
	}
}

// world is a database with people, and a mail server.
type world struct {
	t        *testing.T
	database *db.DB
	address  string // for the server
	conn     *pgx.Conn
	post     *post
	log      *safeBuffer
}

type safeBuffer struct {
	mu sync.Mutex
	b  strings.Builder
}

func (s *safeBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *safeBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

const (
	ann   = "0198f3c1-0000-7000-8000-000000000001"
	bob   = "0198f3c1-0000-7000-8000-000000000002" // deactivated
	space = "0198f3c1-0000-7000-8000-000000000003"
	site  = "0198f3c1-0000-7000-8000-000000000004"
	gone  = "0198f3c1-0000-7000-8000-000000000005" // a deleted workspace
	old   = "0198f3c1-0000-7000-8000-000000000006" // a deleted project
)

func newWorld(t *testing.T, name string) *world {
	t.Helper()
	admin := dbtest.New(t, name, db.Migrations())
	u, err := url.Parse(admin)
	if err != nil {
		t.Fatal(err)
	}
	u.User = url.UserPassword("taskpro_owner", "test")
	if err := db.SetPasswords(t.Context(), u.String(), secretKey); err != nil {
		t.Fatal(err)
	}
	u.User = nil
	w := &world{t: t, address: u.String(), conn: dbtest.Connect(t, admin), post: newPost(t), log: &safeBuffer{}}
	if w.database, err = db.Open(t.Context(), w.address, secretKey); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(w.database.Close)
	w.exec(`insert into auth.users (id, email, name, deactivated_at) values ('` + ann + `', 'ann@x.test', 'Ann Lee', null), ('` + bob + `', 'bob@x.test', 'Bob', now());
		insert into workspaces (id, name, slug, deleted_at) values ('` + space + `', 'Blue Door', 'blue', null), ('` + gone + `', 'Gone', 'gone', now());
		insert into workspace_members (workspace_id, user_id, role) values ('` + space + `', '` + ann + `', 'owner'), ('` + space + `', '` + bob + `', 'owner');
		insert into projects (id, workspace_id, key, name, created_by, deleted_at) values ('` + site + `', '` + space + `', 'WEB', 'Website', '` + ann + `', null), ('` + old + `', '` + space + `', 'OLD', 'Old', '` + ann + `', now())`)
	return w
}

func (w *world) exec(sql string) {
	w.t.Helper()
	if _, err := w.conn.Exec(context.Background(), sql); err != nil {
		w.t.Fatalf("%s: %v", sql, err)
	}
}

func (w *world) text(sql string) (value string) {
	w.t.Helper()
	if err := w.conn.QueryRow(context.Background(), sql).Scan(&value); err != nil {
		w.t.Fatalf("%s: %v", sql, err)
	}
	return value
}

func (w *world) queue(kind mail.Kind, id string) {
	w.t.Helper()
	if err := w.database.Auth(w.t.Context(), func(tx *db.Tx) error {
		return tx.Queue(w.t.Context(), mail.Job{Mail: kind, ID: uuid.MustParse(id)})
	}); err != nil {
		w.t.Fatal(err)
	}
}

func (w *world) start(sender *mail.Sender) (stop func()) {
	w.t.Helper()
	stop, err := Start(context.WithoutCancel(w.t.Context()), w.database, sender, secretKey, slog.New(slog.NewJSONHandler(w.log, nil)))
	if err != nil {
		w.t.Fatal(err)
	}
	stop = sync.OnceFunc(stop)
	w.t.Cleanup(stop)
	return stop
}

// until waits for something that needs a few rounds of River.
func (w *world) until(what string, done func() bool) {
	w.t.Helper()
	for end := time.Now().Add(40 * time.Second); !done(); time.Sleep(50 * time.Millisecond) {
		if time.Now().After(end) {
			w.t.Fatalf("%s: not after 40 seconds. Jobs: %s\n%s", what, w.jobs(), w.log)
		}
	}
}

func (w *world) reaches(step string) {
	w.t.Helper()
	for end := time.After(20 * time.Second); ; {
		select {
		case got := <-w.post.reached:
			if got == step {
				return
			}
		case <-end:
			w.t.Fatalf("the mail server did not reach %q. Jobs: %s", step, w.jobs())
		}
	}
}

func (w *world) jobs() string {
	w.t.Helper()
	return w.text("select coalesce(string_agg(concat_ws(' ', state, attempt, 'faults', coalesce(cardinality(errors), 0)), ', ' order by id), 'none') from river.river_job")
}

func (w *world) are(jobs string) func() bool { return func() bool { return w.jobs() == jobs } }

// later moves everything in the queue into the past.
func (w *world) later(minutes int) {
	w.t.Helper()
	w.exec(fmt.Sprintf(`update river.river_job set attempted_at = attempted_at - interval '%[1]d minutes', scheduled_at = scheduled_at - interval '%[1]d minutes',
		created_at = created_at - interval '%[1]d minutes', finalized_at = finalized_at - interval '%[1]d minutes';
		update river.river_leader set expires_at = expires_at - interval '%[1]d minutes'`, minutes))
}

// clean looks for addresses, names and links in the whole queue and in the log.
func (w *world) clean() {
	w.t.Helper()
	table := w.text("select coalesce(string_agg(j::text || coalesce((select string_agg(e::text, ' ') from unnest(j.errors) e), ''), E'\\n'), '') from river.river_job j")
	if table == "" {
		w.t.Error("the queue is empty: nothing was searched")
	}
	private := regexp.MustCompile(`@|x\.test|tasks\.example|https?:|#|Ann|Bob|Blue Door|Website|[0-9a-f]{12}\.[A-Za-z0-9_-]{20}`)
	for where, text := range map[string]string{"the queue": table, "the log": w.log.String()} {
		for line := range strings.Lines(text) {
			if found := private.FindString(line); found != "" {
				w.t.Errorf("%s contains %q: %s", where, found, line)
			}
		}
	}
	if strings.Contains(w.log.String(), `"level":"ERROR"`) {
		w.t.Errorf("faults in the log:\n%s", w.log)
	}
}

func (w *world) token(id, purpose, newEmail, more string) string {
	w.t.Helper()
	values := map[string]string{"used_at": "null", "expires_at": "now() + interval '1 hour'", "user_id": "'" + ann + "'"}
	column, value, _ := strings.Cut(more, " = ")
	if more != "" {
		values[column] = value
	}
	w.exec(fmt.Sprintf("insert into auth.email_tokens (id, user_id, purpose, new_email, expires_at, used_at) values ('%s', %s, '%s', nullif('%s', ''), %s, %s)",
		id, values["user_id"], purpose, newEmail, values["expires_at"], values["used_at"]))
	return id
}

func (w *world) invitation(id, project, more string) string {
	w.t.Helper()
	values := map[string]string{"workspace_id": "'" + space + "'", "invited_by": "'" + ann + "'", "expires_at": "now() + interval '7 days'", "accepted_at": "null", "cancelled_at": "null"}
	column, value, _ := strings.Cut(more, " = ")
	if more != "" {
		values[column] = value
	}
	in, role := "null", "null"
	if project != "" {
		in, role = "'"+project+"'", "'viewer'"
	}
	w.exec(fmt.Sprintf(`insert into invitations (id, workspace_id, email, role, project_id, project_role, invited_by, expires_at, accepted_at, cancelled_at)
		values ('%s', %s, 'new-%[1]s@x.test', 'member', %[3]s, %s, %s, %s, %s, %s)`, id, values["workspace_id"], in, role,
		values["invited_by"], values["expires_at"], values["accepted_at"], values["cancelled_at"]))
	return id
}

func newID() string { return uuid.Must(uuid.NewV7()).String() }

func TestEveryMail(t *testing.T) {
	w := newWorld(t, "every_mail")
	// Remains of last week, which the leader among the servers removes.
	w.exec(`insert into river.river_job (kind, args, max_attempts, state, finalized_at) values ('send_mail', '{}', 1, 'completed', now() - interval '25 hours'), ('send_mail', '{}', 1, 'cancelled', now() - interval '8 days')`)
	invited := newID()
	wanted := map[string]struct {
		kind    mail.Kind
		to      string
		page    string
		purpose crypto.Purpose
		text    string
	}{
		w.token(newID(), "reset_password", "", ""):                  {mail.ResetPassword, "ann@x.test", "/reset", crypto.LinkReset, "Set a new password"},
		w.token(newID(), "change_email", "ann-new@x.test", ""):      {mail.ConfirmAddress, "ann-new@x.test", "/confirm-email", crypto.LinkEmail, "Confirm"},
		w.token(newID(), "stop_email_change", "ann-new@x.test", ""): {mail.AddressChanging, "ann@x.test", "/stop-email-change", crypto.LinkEmail, "Stop the change"},
		w.invitation(newID(), "", ""):                               {mail.Invitation, "new-", "/invite", crypto.LinkInvite, `Ann Lee invites you to "Blue Door"`},
		w.invitation(invited, site, ""):                             {mail.ProjectInvitation, "new-" + invited + "@x.test", "/invite", crypto.LinkInvite, `Ann Lee invites you to "Website"`},
		ann:                                                         {mail.PasswordStopped, "ann@x.test", "/forgot-password", "", "no longer works"},
	}
	for id, want := range wanted {
		w.queue(want.kind, id)
	}
	w.queue(mail.Test, ann)
	w.start(senderTo(w.post.Addr().String()))
	w.until("seven mails, and no remains", w.are(strings.TrimSuffix(strings.Repeat("completed 1 faults 0, ", 7), ", ")))
	mails := w.post.got()
	if len(mails) != 7 {
		t.Fatalf("%d mails", len(mails))
	}
	for id, want := range wanted {
		i := slices.IndexFunc(mails, func(m received) bool { return strings.Contains(m.id, id) && strings.Contains(m.body, want.text) })
		if i < 0 {
			t.Errorf("%s was not sent: %+v", want.kind, mails)
			continue
		}
		if m := mails[i]; !strings.HasPrefix(m.to, "<"+want.to) {
			t.Errorf("%s went to %s", want.kind, m.to)
		}
		link := regexp.MustCompile(`https://tasks\.example\.com` + want.page + `(?:#(\S+))?\s`).FindStringSubmatch(mails[i].body)
		if link == nil {
			t.Errorf("%s has no link: %s", want.kind, mails[i].body)
		} else if want.purpose != "" {
			if got, err := crypto.OpenLink(secretKey, want.purpose, link[1]); err != nil || got.String() != id {
				t.Errorf("the link of %s opens %v, %v", want.kind, got, err)
			}
		}
	}
	w.clean()
}

func TestMailsNobodyNeeds(t *testing.T) {
	w := newWorld(t, "not_needed")
	for id, kind := range map[string]mail.Kind{
		newID(): mail.ResetPassword, // the row is gone
		w.token(newID(), "reset_password", "", "used_at = now()"):     mail.ResetPassword,
		w.token(newID(), "reset_password", "", "expires_at = now()"):  mail.ResetPassword,
		w.token(newID(), "reset_password", "", "user_id = '"+bob+"'"): mail.ResetPassword,
		w.token(newID(), "change_email", "ann-new@x.test", ""):        mail.AddressChanging, // the row is for the other mail
		w.token(newID(), "stop_email_change", "ann@x.test", ""):       mail.AddressChanging, // too late, the address has changed
		w.invitation(newID(), "", "accepted_at = now()"):              mail.Invitation,
		w.invitation(newID(), "", "cancelled_at = now()"):             mail.Invitation,
		w.invitation(newID(), "", "expires_at = now()"):               mail.Invitation,
		w.invitation(newID(), "", "invited_by = '"+bob+"'"):           mail.Invitation,
		w.invitation(newID(), "", "workspace_id = '"+gone+"'"):        mail.Invitation,
		w.invitation(newID(), old, ""):                                mail.ProjectInvitation,
		bob:                                                           mail.PasswordStopped,
	} {
		w.queue(kind, id)
	}
	w.start(senderTo(w.post.Addr().String()))
	w.until("thirteen quiet ends", w.are(strings.TrimSuffix(strings.Repeat("completed 1 faults 0, ", 13), ", ")))
	if mails := w.post.got(); len(mails) != 0 {
		t.Errorf("sent: %+v", mails)
	}
}

func TestRolledBackSendsNothing(t *testing.T) {
	w := newWorld(t, "rolled_back")
	w.start(senderTo(w.post.Addr().String()))
	fault := errors.New("a fault")
	if err := w.database.Auth(t.Context(), func(tx *db.Tx) error {
		if err := tx.Queue(t.Context(), mail.Job{Mail: mail.PasswordStopped, ID: uuid.MustParse(ann)}); err != nil {
			t.Error(err)
		}
		time.Sleep(1500 * time.Millisecond) // the workers look every second
		return fault
	}); !errors.Is(err, fault) {
		t.Fatal(err)
	}
	w.queue(mail.Test, ann)
	w.until("the mail after it", w.are("completed 1 faults 0"))
	if mails := w.post.got(); len(mails) != 1 || strings.Contains(mails[0].body, "no longer works") {
		t.Errorf("sent: %+v", mails)
	}
}

// A real process is killed: once before the mail server got the mail, and once after that, but before it was recorded.
func TestKilledServer(t *testing.T) {
	for step, copies := range map[string]int{"greeting": 1, "content": 2} {
		t.Run(step, func(t *testing.T) {
			w := newWorld(t, "killed_"+step)
			w.post.answer(step, "")
			child := exec.Command(os.Args[0])
			child.Env = append(os.Environ(), childDB+"="+w.address, childSMTP+"="+w.post.Addr().String())
			child.Stdout = w.log
			if _, err := child.StdinPipe(); err != nil {
				t.Fatal(err)
			}
			if err := child.Start(); err != nil {
				t.Fatal(err)
			}
			defer func() { _ = child.Process.Kill() }()
			w.queue(mail.ResetPassword, w.token(newID(), "reset_password", "", ""))
			w.reaches(step)
			if err := child.Process.Kill(); err != nil {
				t.Fatal(err)
			}
			_ = child.Wait()
			if got := w.jobs(); got != "running 1 faults 0" {
				t.Fatalf("after the kill: %s", got)
			}
			w.post.answer("", "")
			w.later(3) // an hour, as River has it, would be the whole life of the link
			w.start(senderTo(w.post.Addr().String()))
			w.until("the rescue", w.are("retryable 1 faults 1"))
			w.later(1)
			w.until("the second try", w.are("completed 2 faults 1"))
			mails := w.post.got()
			if len(mails) != copies || mails[0].id != mails[len(mails)-1].id {
				t.Errorf("want %d with one Message-ID: %+v", copies, mails)
			}
			w.clean()
		})
	}
}

// A stop gives the job back, and the next start sends at once.
func TestStopInTheMiddle(t *testing.T) {
	w := newWorld(t, "stopped")
	w.post.answer("greeting", "")
	w.queue(mail.Test, ann)
	stop := w.start(senderTo(w.post.Addr().String()))
	w.reaches("greeting")
	start := time.Now()
	stop()
	if took := time.Since(start); took < finishTime-time.Second || took > finishTime+3*time.Second {
		t.Errorf("the job had %v to finish", took)
	}
	if got := w.jobs(); got != "available 0 faults 0" {
		t.Errorf("after the stop: %s", got)
	}
	w.post.answer("", "")
	w.start(senderTo(w.post.Addr().String()))
	w.until("sent after the start", w.are("completed 1 faults 0"))

	// Every job may run twice. Both copies are the same mail.
	w.exec("update river.river_job set state = 'available', finalized_at = null")
	w.until("sent again", w.are("completed 2 faults 0"))
	if mails := w.post.got(); len(mails) != 2 || mails[0].id != mails[1].id {
		t.Errorf("%+v", mails)
	}
	w.clean()
}

func TestFaultsOfTheMailServer(t *testing.T) {
	w := newWorld(t, "faults")
	w.start(senderTo(w.post.Addr().String()))
	w.post.answer("RCPT", "450 4.2.1 ann@x.test later, see https://tasks.example.com/reset#x")
	w.queue(mail.ResetPassword, w.token(newID(), "reset_password", "", ""))
	w.until("the first fault", w.are("retryable 1 faults 1"))
	if wait := w.text("select round(extract(epoch from scheduled_at - attempted_at) / 60) from river.river_job"); wait != "1" {
		t.Errorf("the next try comes after %s minutes", wait)
	}
	state, err := ReadMailState(t.Context(), w.database, senderTo("127.0.0.1:1"))
	if err != nil || state.Works() || state.Waiting != 1 || state.Failed != 0 || !strings.Contains(state.LastFault, "refuses the recipient (450 4.2.1)") {
		t.Errorf("%+v, %v", state, err)
	}
	// Its link ends before another try.
	w.exec("update auth.email_tokens set expires_at = now() + interval '90 seconds'")
	w.later(1)
	w.until("the last try", w.are("cancelled 2 faults 2"))

	w.post.answer("RCPT", "550 5.1.1 <ann@x.test> unknown")
	w.queue(mail.Test, ann)
	w.until("refused for good", w.are("cancelled 2 faults 2, cancelled 1 faults 1"))
	state, err = ReadMailState(t.Context(), w.database, senderTo("127.0.0.1:1"))
	if err != nil || state.Works() || state.Waiting != 0 || state.Failed != 2 || !strings.Contains(state.LastFault, "(550 5.1.1)") {
		t.Errorf("%+v, %v", state, err)
	}

	w.post.answer("", "")
	w.queue(mail.Test, ann)
	w.until("it works again", w.are("cancelled 2 faults 2, cancelled 1 faults 1, completed 1 faults 0"))
	if state, err = ReadMailState(t.Context(), w.database, senderTo("127.0.0.1:1")); err != nil || !state.Works() || state.Failed != 2 {
		t.Errorf("%+v, %v", state, err)
	}
	w.clean()
}

func TestWithoutMailServer(t *testing.T) {
	w := newWorld(t, "no_server")
	w.start(nil)
	w.queue(mail.Test, ann)
	w.until("the end", w.are("cancelled 1 faults 1"))
	state, err := ReadMailState(t.Context(), w.database, nil)
	if err != nil || state.Server || state.Works() || state.Failed != 1 || !strings.Contains(state.LastFault, "TASKPRO_SMTP_URL") {
		t.Errorf("%+v, %v", state, err)
	}
	w.clean()
}
