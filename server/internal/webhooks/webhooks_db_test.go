package webhooks

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	standard "github.com/standard-webhooks/standard-webhooks/libraries/go"

	"github.com/KevinPanchal2444/taskpro/server/internal/access"
	"github.com/KevinPanchal2444/taskpro/server/internal/db"
	"github.com/KevinPanchal2444/taskpro/server/internal/db/dbtest"
	"github.com/KevinPanchal2444/taskpro/server/internal/feed"
	"github.com/KevinPanchal2444/taskpro/server/internal/outbound"
	"github.com/KevinPanchal2444/taskpro/server/internal/projects"
	"github.com/KevinPanchal2444/taskpro/server/internal/tasks"
	"github.com/KevinPanchal2444/taskpro/server/internal/workspaces"
)

func TestMain(m *testing.M) { dbtest.Main(m) }

func id(name string) uuid.UUID { return uuid.MustParse(dbtest.ID(name)) }

var here = []netip.Prefix{netip.MustParsePrefix("127.0.0.0/8"), netip.MustParsePrefix("::1/128")}

type got struct {
	header http.Header
	body   []byte
	Type   string
	Data   map[string]any
}

// receiver is the other side. It answers 204, or with what answer says.
type receiver struct {
	*httptest.Server
	mu     sync.Mutex
	all    []got
	answer atomic.Pointer[http.HandlerFunc]
}

func newReceiver(t *testing.T) *receiver {
	r := &receiver{}
	r.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		if answer := r.answer.Load(); answer != nil {
			(*answer)(w, q)
			return
		}
		g := got{header: q.Header}
		g.body, _ = io.ReadAll(q.Body)
		if err := json.Unmarshal(g.body, &g); err != nil {
			t.Error(err)
		}
		r.mu.Lock()
		defer r.mu.Unlock()
		r.all = append(r.all, g)
		w.WriteHeader(http.StatusNoContent)
	}))
	t.Cleanup(r.Close)
	return r
}

func (r *receiver) answers(do http.HandlerFunc) {
	if do == nil {
		r.answer.Store(nil)
		return
	}
	r.answer.Store(&do)
}

func (r *receiver) take() []got {
	r.mu.Lock()
	defer r.mu.Unlock()
	all := r.all
	r.all = nil
	return all
}

type space struct {
	*Service
	t    *testing.T
	exec func(string, ...any)
	text func(string, ...any) string
}

func newSpace(t *testing.T, name string) *space {
	t.Parallel()
	d, admin := dbtest.Open(t, name)
	dbtest.Fill(t, admin)
	conn := dbtest.Connect(t, admin)
	s := &space{&Service{DB: d, Outside: outbound.NewClient(here), SecretKey: dbtest.Key, Log: slog.New(slog.NewTextHandler(t.Output(), nil))}, t, nil, nil}
	s.exec = func(sql string, values ...any) {
		t.Helper()
		if _, err := conn.Exec(t.Context(), sql, values...); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
	}
	s.text = func(sql string, values ...any) (value string) {
		t.Helper()
		if err := conn.QueryRow(t.Context(), "select coalesce(("+sql+")::text, '')", values...).Scan(&value); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
		return value
	}
	s.exec("delete from webhooks")
	return s
}

func (s *space) try(who string, do func(context.Context, *db.Tx, feed.Origin) error) error {
	workspace := uuid.MustParse(dbtest.One)
	return s.DB.Change(s.t.Context(), db.Who{User: id(who), Workspace: workspace}, func(tx *db.Tx) error {
		return do(s.t.Context(), tx, feed.Origin{Workspace: workspace, Via: "web"})
	})
}

func (s *space) as(who string, do func(context.Context, *db.Tx, feed.Origin) error) {
	s.t.Helper()
	if err := s.try(who, do); err != nil {
		s.t.Fatalf("%s: %v", who, err)
	}
}

func (s *space) add(who string, project *uuid.UUID, address string, kinds ...string) (hook uuid.UUID, secret string) {
	s.t.Helper()
	s.as(who, func(ctx context.Context, tx *db.Tx, by feed.Origin) (err error) {
		hook, secret, err = s.Add(ctx, tx, by, project, address, kinds)
		return err
	})
	return hook, secret
}

func (s *space) task(project, title string) {
	s.t.Helper()
	s.as(map[bool]string{true: "pman", false: "owner"}[project == "priv"], func(ctx context.Context, tx *db.Tx, by feed.Origin) error { // the owner does not see the private one
		_, event, err := tasks.Create(ctx, tx, id(project), tasks.Change{Title: &title})
		if err != nil {
			return err
		}
		return feed.Add(ctx, tx, by, event)
	})
}

// send makes one attempt for everything that is due, one after the other.
func (s *space) send() {
	s.t.Helper()
	for before := ""; ; {
		next := s.text("select id from webhook_deliveries where state = 'waiting' and next_at <= now() order by next_at, id limit 1")
		if next == "" {
			return
		}
		if next == before {
			s.t.Fatalf("an attempt changed nothing: %s", s.states())
		}
		before = next
		s.deliver(s.t.Context(), uuid.MustParse(next))
	}
}

// later lets time pass.
func (s *space) later(d time.Duration) {
	s.t.Helper()
	s.exec("update webhook_deliveries set next_at = next_at - $1::interval", d)
	s.exec("update webhooks set failing_since = failing_since - $1::interval, old_secret_until = old_secret_until - $1::interval", d)
}

func (s *space) states() string {
	s.t.Helper()
	return s.text("select string_agg(event_kind || ' ' || state || ' ' || attempts || ' ' || coalesce(response_status::text, '-') || ' ' || coalesce(problem, '-'), ', ' order by event_seq) from webhook_deliveries")
}

func verify(t *testing.T, g got, secret string) error {
	t.Helper()
	w, err := standard.NewWebhook(secret)
	if err != nil {
		t.Fatal(err)
	}
	return w.Verify(g.body, g.header)
}

func TestMessages(t *testing.T) {
	s, r := newSpace(t, "hooks_messages"), newReceiver(t)
	_, secret := s.add("owner", nil, r.URL+"/all?key=x", "task.created", "member.role_changed")
	open := id("open")
	_, other := s.add("pman", &open, r.URL+"/open", "task.created")
	s.task("open", "Call the plumber")
	s.task("priv", "Nobody hears of this")
	s.send()
	all := r.take()
	if len(all) != 2 {
		t.Fatalf("%d messages, %s", len(all), s.states())
	}
	for _, g := range all {
		if errors.Join(verify(t, g, secret)) != nil == (errors.Join(verify(t, g, other)) != nil) {
			t.Error("each message has the signature of its own webhook and no other")
		}
		task, _ := g.Data["task"].(map[string]any)
		if g.Type != "task.created" || g.Data["workspace_id"] != dbtest.One || g.Data["project_id"] != dbtest.ID("open") || g.Data["actor_id"] != dbtest.ID("owner") || g.Data["seq"] == nil ||
			task["title"] != "Call the plumber" || task["id"] != g.Data["task_id"] || g.header.Get("Content-Type") != "application/json" {
			t.Errorf("%s", g.body)
		}
		g.body = append(g.body, ' ')
		if verify(t, g, secret) == nil || verify(t, g, other) == nil {
			t.Error("a changed message is accepted")
		}
	}
	if all[0].header.Get("Webhook-Id") == all[1].header.Get("Webhook-Id") {
		t.Error("two messages with one id")
	}
	if got := s.states(); got != "task.created sent 1 204 -, task.created sent 1 204 -" {
		t.Error(got)
	}
	// The whole address can hold a secret, so the audit log has only the host.
	if got := s.text("select data from events where kind = 'webhook.created' order by seq limit 1"); strings.Contains(got, "key") || !strings.Contains(got, strings.TrimPrefix(r.URL, "http://")) {
		t.Error(got)
	}
}

// For a day after a new secret both are right, then only the new one.
func TestNewSecret(t *testing.T) {
	s, r := newSpace(t, "hooks_secret"), newReceiver(t)
	hook, old := s.add("owner", nil, r.URL, "task.created")
	var secret string
	s.as("owner", func(ctx context.Context, tx *db.Tx, by feed.Origin) (err error) {
		secret, err = s.ChangeSecret(ctx, tx, by, hook)
		return err
	})
	for _, c := range []struct {
		after    time.Duration
		oldWorks bool
	}{{0, true}, {23 * time.Hour, true}, {2 * time.Hour, false}} {
		s.later(c.after)
		s.task("open", "x")
		s.send()
		all := r.take()
		if len(all) != 1 {
			t.Fatal(len(all), s.states())
		}
		if err := verify(t, all[0], secret); err != nil {
			t.Error(c.after, err)
		}
		if works := verify(t, all[0], old) == nil; works != c.oldWorks {
			t.Errorf("after another %s the old secret works: %v", c.after, works)
		}
	}
	if s.text("select string_agg(encode(secret_sealed, 'escape'), '') from webhooks") == "" || strings.Contains(s.text("select encode(secret_sealed, 'escape') from webhooks"), secret) {
		t.Error("the secret is not sealed")
	}
}

// Everything arrives afterwards, and each message only once.
func TestReceiverDownForSixHours(t *testing.T) {
	s, r := newSpace(t, "hooks_down"), newReceiver(t)
	s.add("owner", nil, r.URL, "task.created")
	asked := map[string]int{}
	r.answers(func(w http.ResponseWriter, q *http.Request) {
		asked[q.Header.Get("Webhook-Id")]++
		w.WriteHeader(http.StatusBadGateway)
	})
	const step = 10 * time.Minute
	for passed := time.Duration(0); passed < 6*time.Hour; passed += step {
		if passed%time.Hour == 0 {
			s.task("open", fmt.Sprint(passed))
		}
		s.send()
		s.later(step)
	}
	if got := s.text("select enabled and failing_since is not null from webhooks"); got != "true" {
		t.Error("it is switched off too early, or does not know that it fails")
	}
	r.answers(nil)
	for range 24 * 6 {
		s.send()
		s.later(step)
	}
	seen := map[string]int{}
	for _, g := range r.take() {
		seen[g.header.Get("Webhook-Id")]++
	}
	if len(seen) != 6 || len(asked) != 6 {
		t.Errorf("%d of 6 messages arrived, %d were tried: %s", len(seen), len(asked), s.states())
	}
	for name, times := range seen {
		if times != 1 || asked[name] == 0 {
			t.Errorf("%s arrived %d times and was tried %d times before", name, times, asked[name])
		}
	}
	if got := s.text("select count(*) from webhooks where failing_since is not null"); got != "0" {
		t.Error("it still counts as failing")
	}
}

// After nine attempts a message is given up, and after three days without success the webhook is switched off.
func TestReceiverGone(t *testing.T) {
	s, r := newSpace(t, "hooks_gone"), newReceiver(t)
	hook, _ := s.add("owner", nil, r.URL, "task.created")
	r.answers(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusInternalServerError) })
	s.task("open", "first")
	hours := 0
	for ; s.text("select state from webhook_deliveries") == "waiting" && hours < 100; hours++ {
		s.send()
		s.later(time.Hour)
	}
	if got := s.states(); got != "task.created failed 9 500 refused" || hours < 24 || hours > 36 {
		t.Errorf("%s after %d hours", got, hours)
	}
	mails := "select count(*) from river.river_job where kind = 'send_mail' and args->>'mail' = 'webhook_off'"
	for ; s.text("select enabled from webhooks") == "true" && hours < 200; hours++ {
		if s.text(mails) != "0" {
			t.Fatal("a mail before it is switched off")
		}
		s.task("open", "x")
		s.send()
		s.later(time.Hour)
	}
	if hours < 72 || hours > 74 {
		t.Errorf("switched off after %d hours", hours)
	}
	s.task("open", "nobody is told")
	ends := s.text("select count(*) from webhook_deliveries where state = 'waiting' or problem = 'off'")
	s.later(100 * time.Hour)
	s.send()
	if got := s.text("select count(*) from webhook_deliveries where problem = 'off' and state = 'failed'"); got != ends || ends == "0" {
		t.Errorf("%s of %s messages ended with the webhook", got, ends)
	}
	if got := s.text(mails+" and args->>'id' = $1", hook.String()); got != "1" {
		t.Errorf("%s mails", got)
	}
	if got := s.text("select via || ' ' || (actor_id is null) from events where kind = 'webhook.updated'"); got != "system true" {
		t.Errorf("the audit log says %q", got)
	}
	// Switched on again, one message is sent again with the same id.
	r.answers(nil)
	again := uuid.MustParse(s.text("select id from webhook_deliveries where problem = 'off' limit 1"))
	retry := func(ctx context.Context, tx *db.Tx, _ feed.Origin) error { return SendAgain(ctx, tx, hook, again) }
	if err := s.try("owner", retry); !errors.Is(err, ErrOff) {
		t.Errorf("sent again to a webhook that is off: %v", err)
	}
	s.as("owner", func(ctx context.Context, tx *db.Tx, by feed.Origin) error {
		return Change(ctx, tx, by, hook, Wish{Enabled: new(true)})
	})
	s.as("owner", retry)
	if err := s.try("owner", retry); !errors.Is(err, access.ErrHidden) {
		t.Errorf("sent again although it waits: %v", err)
	}
	s.send()
	if all := r.take(); len(all) != 1 || all[0].header.Get("Webhook-Id") != again.String() {
		t.Errorf("%d messages", len(all))
	}
}

// What a webhook may hear of is asked again when the message is sent.
func TestNoLongerVisible(t *testing.T) {
	s, r := newSpace(t, "hooks_hidden"), newReceiver(t)
	_, whole := s.add("owner", nil, r.URL+"/all", "task.created", "task.updated", "task.linked")
	open := id("open")
	s.add("pman", &open, r.URL+"/open", "task.created")
	link := func(from, to string) {
		s.as("pman", func(ctx context.Context, tx *db.Tx, by feed.Origin) error {
			events, err := tasks.Link(ctx, tx, id(from), id(to), "duplicates")
			if err != nil {
				return err
			}
			return feed.Add(ctx, tx, by, events...)
		})
	}
	link("topen", "tpriv") // names a task in a private project
	if got := s.states(); got != "" {
		t.Errorf("told of a link to a private task: %s", got)
	}
	link("topen", "tlook")
	if got := strings.Count(s.states(), "task.linked"); got != 2 {
		t.Errorf("told %d times of a link between two open projects", got)
	}
	s.send()
	r.take()
	s.task("open", "x")
	private := "private"
	s.as("owner", func(ctx context.Context, tx *db.Tx, by feed.Origin) error {
		return projects.Update(ctx, tx, workspaces.Actor{User: id("owner"), Origin: by}, open, projects.Change{Visibility: &private})
	})
	s.task("open", "y")
	s.send()
	all := r.take()
	if len(all) != 2 || verify(t, all[0], whole) == nil || verify(t, all[1], whole) == nil {
		t.Errorf("%d messages, and the webhook of the whole workspace hears of a private project: %s", len(all), s.states())
	}
	if got := s.text("select string_agg(state || ' ' || attempts || ' ' || problem, ', ') from webhook_deliveries where problem is not null"); got != "failed 0 hidden" {
		t.Error(got)
	}
	// The task has moved since to where the webhook does not reach, so the message says only that it was there.
	s.exec("delete from webhook_deliveries")
	s.task("look", "moves")
	moved := uuid.MustParse(s.text("select id from tasks where title = 'moves'"))
	s.as("pcon", func(ctx context.Context, tx *db.Tx, by feed.Origin) error {
		_, events, err := tasks.Transfer(ctx, tx, []tasks.One{{ID: moved}}, tasks.Destination{Project: id("priv")})
		if err != nil {
			return err
		}
		return feed.Add(ctx, tx, by, events...)
	})
	s.send()
	if all := r.take(); len(all) != 1 || all[0].Data["task"] != nil || all[0].Data["task_id"] != moved.String() {
		t.Errorf("%d messages about a task that has moved", len(all))
	}
}

// A message that cannot be made does not hold up the others, and is given up at last.
func TestBrokenEvent(t *testing.T) {
	s, r := newSpace(t, "hooks_broken"), newReceiver(t)
	s.add("owner", nil, r.URL, "task.created")
	s.task("open", "x")
	s.exec("update events set data = '[1]' where kind = 'task.created' and seq > 100")
	s.task("open", "y")
	for range 30 {
		s.send()
		s.later(time.Hour)
	}
	if got := s.states(); len(r.take()) != 1 || got != "task.created failed 9 - internal, task.created sent 1 204 -" {
		t.Error(got)
	}
	if got := s.text("select count(*) from webhooks where failing_since is null and enabled"); got != "1" {
		t.Error("the receiver is blamed for it")
	}
}

// What a receiver answers, and where an address can lead.
func TestProblems(t *testing.T) {
	s, r := newSpace(t, "hooks_problems"), newReceiver(t)
	encrypted := httptest.NewTLSServer(http.NotFoundHandler())
	defer encrypted.Close()
	secretAsked := false
	r.answers(func(w http.ResponseWriter, q *http.Request) {
		switch q.URL.Path {
		case "/away":
			http.Redirect(w, q, "/secret", http.StatusTemporaryRedirect)
		case "/secret":
			secretAsked = true
		case "/slow":
			select {
			case <-q.Context().Done():
			case <-time.After(2 * patience):
			}
		case "/drip": // the beginning of an answer comes at once, its end never
			w.WriteHeader(http.StatusOK)
			for range 1000 {
				if _, err := io.WriteString(w, "x"); err != nil {
					return
				}
				w.(http.Flusher).Flush()
				select {
				case <-q.Context().Done():
					return
				case <-time.After(100 * time.Millisecond):
				}
			}
		default:
			w.WriteHeader(http.StatusTeapot)
		}
	})
	port := r.URL[strings.LastIndex(r.URL, ":"):]
	closed := *s.Service
	closed.Outside = outbound.NewClient(nil) // as it is set up, without TASKPRO_ALLOW_PRIVATE_NETS
	var all sync.WaitGroup
	for _, c := range []struct {
		with    *Service
		address string
		want    string
	}{
		{s.Service, r.URL + "/away", "307 redirect"}, {s.Service, r.URL + "/other", "418 refused"}, {s.Service, r.URL + "/slow", "0 slow"}, {s.Service, r.URL + "/drip", "200 "},
		{s.Service, encrypted.URL, "0 certificate"}, {s.Service, "http://127.0.0.1:1", "0 no_answer"}, {s.Service, "https://no-such-host.invalid", "0 no_answer"},
		{&closed, r.URL, "0 blocked"}, {&closed, "http://localhost" + port, "0 blocked"}, {&closed, "http://[::1]" + port, "0 blocked"}, {&closed, "http://[::ffff:127.0.0.1]" + port, "0 blocked"},
		{&closed, encrypted.URL, "0 blocked"}, {&closed, "https://10.0.0.1", "0 blocked"}, {&closed, "https://169.254.169.254/latest", "0 blocked"}, {&closed, "https://[fd00::1]", "0 blocked"},
		{&closed, "http://8.8.8.8", "0 blocked"}, // it would go over the internet without encryption
	} {
		hook, _ := s.add("owner", nil, c.address, "task.created")
		s.as("owner", func(ctx context.Context, tx *db.Tx, by feed.Origin) error { return Test(ctx, tx, by, hook) })
		delivery := uuid.MustParse(s.text("select id from webhook_deliveries where webhook_id = $1", hook))
		all.Go(func() {
			begin := time.Now()
			c.with.deliver(s.t.Context(), delivery)
			if took := time.Since(begin); took > patience+3*time.Second {
				t.Errorf("%s: %s", c.address, took)
			}
		})
		defer func() {
			if got := s.text("select coalesce(response_status, 0) || ' ' || coalesce(problem, '') from webhook_deliveries where id = $1", delivery); got != c.want {
				t.Errorf("%s: %q, want %q", c.address, got, c.want)
			}
		}()
	}
	all.Wait()
	if secretAsked {
		t.Error("it followed a redirect")
	}
}

func TestWhoMay(t *testing.T) {
	s := newSpace(t, "hooks_who")
	open, priv := id("open"), id("priv")
	add := func(project *uuid.UUID, address string, kinds ...string) func(context.Context, *db.Tx, feed.Origin) error {
		return func(ctx context.Context, tx *db.Tx, by feed.Origin) error {
			_, _, err := s.Add(ctx, tx, by, project, address, kinds)
			return err
		}
	}
	for _, c := range []struct {
		who     string
		project *uuid.UUID
		want    error
	}{{"admin", nil, nil}, {"member", nil, access.ErrForbidden}, {"pman", nil, access.ErrForbidden}, {"pman", &priv, nil}, {"pcon", &priv, access.ErrForbidden}, {"member", &priv, access.ErrHidden}} {
		if err := s.try(c.who, add(c.project, "https://x.test", "task.created")); !errors.Is(err, c.want) || (err == nil) != (c.want == nil) {
			t.Errorf("%s: %v, want %v", c.who, err, c.want)
		}
	}
	for _, address := range []string{"", "x.test", "ftp://x.test", "file:///etc/passwd", "https://", "https://a:b@x.test", "https://x.test/#a", "https:x.test", "https://x.test/" + strings.Repeat("x", 2000)} {
		if s.try("owner", add(nil, address, "task.created")) == nil {
			t.Errorf("%q is taken as an address", address)
		}
	}
	for _, c := range []struct {
		project *uuid.UUID
		kinds   []string
	}{{nil, nil}, {nil, []string{"task.created", "token.created"}}, {nil, []string{"webhook.tested"}}, {&open, []string{"member.joined"}}} {
		if s.try("owner", add(c.project, "https://x.test", c.kinds...)) == nil {
			t.Errorf("%v are taken as kinds", c.kinds)
		}
	}
	// Who no longer manages the project no longer sees its webhook.
	hook := uuid.MustParse(s.text("select id from webhooks where project_id = $1", priv))
	look := func(ctx context.Context, tx *db.Tx, _ feed.Origin) error {
		if _, err := Deliveries(ctx, tx, hook); err != nil {
			return err
		}
		return feed.ErrUnchanged
	}
	remove := func(ctx context.Context, tx *db.Tx, by feed.Origin) error { return Delete(ctx, tx, by, hook) }
	if err := s.try("pman", look); !errors.Is(err, feed.ErrUnchanged) {
		t.Error(err)
	}
	s.exec("update project_members set role = 'contributor' where project_id = $1 and user_id = $2", priv, id("pman"))
	for _, do := range []func(context.Context, *db.Tx, feed.Origin) error{look, remove} {
		if err := s.try("pman", do); !errors.Is(err, access.ErrHidden) && !errors.Is(err, access.ErrForbidden) {
			t.Errorf("somebody who no longer manages the project: %v", err)
		}
	}
}

// Run sends by itself, at most five at once to one receiver, and one to a receiver that does not answer.
func TestRun(t *testing.T) {
	s, r := newSpace(t, "hooks_run"), newReceiver(t)
	s.add("owner", nil, r.URL, "task.created")
	var now, most, asked atomic.Int32
	var status atomic.Int32
	var pause atomic.Int64
	status.Store(http.StatusOK)
	pause.Store(int64(50 * time.Millisecond))
	r.answers(func(w http.ResponseWriter, _ *http.Request) {
		asked.Add(1)
		for n := now.Add(1); n > most.Load(); {
			most.Store(n)
		}
		time.Sleep(time.Duration(pause.Load()))
		now.Add(-1)
		w.WriteHeader(int(status.Load()))
	})
	for range 30 {
		s.task("open", "x")
	}
	ctx, stop := context.WithCancel(t.Context())
	ended := make(chan struct{})
	go func() { s.Run(ctx); close(ended) }()
	wait := func(what, sql, want string) {
		t.Helper()
		for end := time.Now().Add(30 * time.Second); s.text(sql) != want; time.Sleep(20 * time.Millisecond) {
			if time.Now().After(end) {
				t.Fatalf("%s: %s", what, s.states())
			}
		}
	}
	wait("all are sent", "select count(*) from webhook_deliveries where state = 'sent'", "30")
	if most.Load() > mostOfOne || most.Load() < 2 || asked.Load() != 30 {
		t.Errorf("%d at once, %d requests", most.Load(), asked.Load())
	}
	status.Store(http.StatusInternalServerError)
	pause.Store(int64(lookEvery * 3 / 2)) // so that it looks again meanwhile
	s.exec("update webhooks set failing_since = now()")
	most.Store(0)
	for range 4 {
		s.task("open", "y")
	}
	wait("all are tried", "select count(*) from webhook_deliveries where state = 'waiting' and attempts = 1", "4")
	if most.Load() != 1 {
		t.Errorf("%d at once to a receiver that does not answer", most.Load())
	}
	stop()
	select {
	case <-ended:
	case <-time.After(5 * time.Second):
		t.Error("it does not stop")
	}
}

// Changes of tasks, of webhooks and the sending lock the same rows. None may wait for another that waits for it.
func TestAllAtTheSameMoment(t *testing.T) {
	s, r := newSpace(t, "hooks_together"), newReceiver(t)
	ctx, stop := context.WithCancel(t.Context())
	ended := make(chan struct{})
	go func() { s.Run(ctx); close(ended) }()
	before := s.text("select deadlocks from pg_stat_database where datname = current_database()")
	var all sync.WaitGroup
	for n := range 4 {
		all.Go(func() {
			for range 25 {
				if err := s.try("owner", func(ctx context.Context, tx *db.Tx, by feed.Origin) error {
					_, event, err := tasks.Create(ctx, tx, id("open"), tasks.Change{Title: new("x")})
					if err != nil {
						return err
					}
					return feed.Add(ctx, tx, by, event)
				}); err != nil {
					t.Errorf("task: %v", err)
				}
			}
		})
		all.Go(func() {
			for range 10 {
				var hook uuid.UUID
				steps := []func(context.Context, *db.Tx, feed.Origin) error{
					func(ctx context.Context, tx *db.Tx, by feed.Origin) (err error) {
						hook, _, err = s.Add(ctx, tx, by, nil, r.URL, []string{"task.created"})
						return err
					},
					func(ctx context.Context, tx *db.Tx, by feed.Origin) error {
						return Change(ctx, tx, by, hook, Wish{URL: new(r.URL + fmt.Sprint("/", n))})
					},
					func(ctx context.Context, tx *db.Tx, by feed.Origin) error { return Delete(ctx, tx, by, hook) },
				}
				for i, step := range steps {
					if err := s.try("admin", step); err != nil {
						t.Errorf("step %d: %v", i, err)
					}
					time.Sleep(20 * time.Millisecond)
				}
			}
		})
	}
	all.Wait()
	stop()
	<-ended
	time.Sleep(time.Second) // PostgreSQL counts with a delay
	if after := s.text("select deadlocks from pg_stat_database where datname = current_database()"); after != before {
		t.Errorf("%s deadlocks, before %s", after, before)
	}
}

// Deleting takes the webhook first and then its deliveries. Whoever writes down how an attempt ended has to do the same.
func TestDeletedWhileSending(t *testing.T) {
	s, r := newSpace(t, "hooks_deleted"), newReceiver(t)
	hook, _ := s.add("owner", nil, r.URL, "task.created")
	s.task("open", "x")
	r.answers(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusInternalServerError) })
	before := s.text("select deadlocks from pg_stat_database where datname = current_database()")
	s.exec("begin")
	s.exec("select from webhooks where id = $1 for update", hook)
	delivery := uuid.MustParse(s.text("select id from webhook_deliveries"))
	ended := make(chan struct{})
	go func() { s.deliver(t.Context(), delivery); close(ended) }()
	for end := time.Now().Add(20 * time.Second); s.text("select count(*) from pg_locks where not granted") == "0"; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("the end of the attempt does not wait for the webhook")
		}
	}
	s.exec("delete from webhooks where id = $1", hook)
	s.exec("commit")
	<-ended
	time.Sleep(time.Second) // PostgreSQL counts with a delay
	if after := s.text("select deadlocks from pg_stat_database where datname = current_database()"); after != before {
		t.Error("the two waited for each other")
	}
	if got := s.states(); got != "" {
		t.Error(got)
	}
}

func TestPausesLastAboutADay(t *testing.T) {
	var all time.Duration
	for _, p := range pauses {
		all += p
	}
	if all < 24*time.Hour || all > 30*time.Hour || len(pauses) != 8 || !slices.IsSorted(pauses) {
		t.Errorf("%d pauses, %s", len(pauses), all)
	}
}

// The example of the specification.
func TestSign(t *testing.T) {
	got, err := sign("whsec_MfKQ9r8GKYqrTwjUPD8ILPZIo2LaLaSw", "msg_p5jXN8AQM9LWM0D4loKWxJek", "1614265330", []byte(`{"test": 2432232314}`)) // gitleaks:allow, from the specification
	if want := "v1,g0hM9SsE+OTPJTGt/tmIKtSyZlE3uFJELVlNIOLJ1OE="; err != nil || got != want {
		t.Errorf("%s %v", got, err)
	}
}
