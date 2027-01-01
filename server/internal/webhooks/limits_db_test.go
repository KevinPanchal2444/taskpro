package webhooks

import (
	"bytes"
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/KevinPanchal2444/taskpro/server/internal/db"
	"github.com/KevinPanchal2444/taskpro/server/internal/db/dbtest"
	"github.com/KevinPanchal2444/taskpro/server/internal/db/gen"
	"github.com/KevinPanchal2444/taskpro/server/internal/feed"
	"github.com/KevinPanchal2444/taskpro/server/internal/tasks"
)

// comments is a change of 500 tasks of one project.
func (s *space) comments() error {
	return s.try("owner", func(ctx context.Context, tx *db.Tx, by feed.Origin) error {
		events := make([]feed.Kind, 500)
		for i := range events {
			events[i] = feed.CommentCreated{Project: id("open"), Task: id("topen"), Comment: uuid.New()}
		}
		return feed.Add(ctx, tx, by, events...)
	})
}

// Whoever may make projects could otherwise stop everybody's work with webhooks of their own: a change would reach the
// limit of 15 seconds for one statement.
func TestManyWebhooksOfOthers(t *testing.T) {
	s := newSpace(t, "hooks_many")
	s.exec(`insert into projects (id, workspace_id, key, name, visibility, created_by) select t.id('other' || n), $1, 'OTHER' || n, 'other' || n, 'private', t.id('owner') from generate_series(1, 100) n`, dbtest.One)
	s.exec(`insert into webhooks (workspace_id, project_id, url, secret_sealed, event_kinds, created_by) select $1, t.id('other' || p), 'https://x.test', 'x', '{comment.created}', t.id('owner') from generate_series(1, 100) p, generate_series(1, 20)`, dbtest.One)
	s.exec("analyze webhooks")
	begin := time.Now()
	if err := s.comments(); err != nil {
		t.Fatalf("after %s: %v", time.Since(begin), err)
	}
	t.Logf("500 events beside 2000 webhooks of other projects: %s", time.Since(begin))
	if got := s.states(); got != "" {
		t.Error(got)
	}
	// As many as one project can have: its own, and those of the workspace.
	s.exec(`update webhooks set project_id = case when id in (select id from webhooks order by id limit 20) then t.id('open') end where id in (select id from webhooks order by id limit 40)`)
	begin = time.Now()
	if err := s.comments(); err != nil {
		t.Fatalf("after %s: %v", time.Since(begin), err)
	}
	t.Logf("500 events for 40 webhooks: %s", time.Since(begin))
	if got := s.text("select count(*) from webhook_deliveries"); got != "20000" {
		t.Errorf("%s messages", got)
	}
}

// A receiver that is down must not fill the database. What is too much can be seen, and sent again.
func TestTooManyWaiting(t *testing.T) {
	s := newSpace(t, "hooks_waiting")
	hook, _ := s.add("owner", nil, "https://x.test", "task.created")
	s.exec("insert into webhook_deliveries (workspace_id, webhook_id, event_seq, event_kind, state) select $1, $2, -n, 'task.created', 'waiting' from generate_series(1, 4999) n", dbtest.One, hook)
	s.task("open", "the last that fits")
	s.task("open", "too much")
	if got := s.text("select string_agg(concat_ws(' ', state, problem, finished_at is null), ', ' order by event_seq) from webhook_deliveries where event_seq > 0"); got != "waiting t, failed too_many f" {
		t.Error(got)
	}
	s.as("owner", func(ctx context.Context, tx *db.Tx, by feed.Origin) error { return Test(ctx, tx, by, hook) })
	if got := s.text("select state from webhook_deliveries where event_kind = 'webhook.tested'"); got != "waiting" {
		t.Errorf("a test is %s", got)
	}
}

// Receivers that take their time use up neither the places of another workspace nor those of a quick one beside them.
func TestSlowReceivers(t *testing.T) {
	s, slow, quick := newSpace(t, "hooks_slow"), newReceiver(t), newReceiver(t)
	slow.answers(func(w http.ResponseWriter, q *http.Request) {
		select {
		case <-q.Context().Done():
		case <-time.After(3 * time.Second):
		}
		w.WriteHeader(http.StatusOK)
	})
	s.exec(`insert into projects (id, workspace_id, key, name, visibility, created_by) select t.id('many' || n), $1, 'MANY' || n, 'many' || n, 'workspace', t.id('owner') from generate_series(1, 2) n`, dbtest.One)
	s.exec(`insert into webhooks (id, workspace_id, project_id, url, secret_sealed, event_kinds, created_by) select t.id('slow' || p || '.' || n), $1, t.id('many' || p), $2, 'x', '{task.created}', t.id('owner') from generate_series(1, 2) p, generate_series(1, 15) n`, dbtest.One, slow.URL)
	s.exec("insert into webhooks (id, workspace_id, url, secret_sealed, event_kinds, created_by) values (t.id('beside'), $1, $2, 'x', '{task.created}', t.id('owner')), (t.id('elsewhere'), $3, $2, 'x', '{project.updated}', t.id('both'))", dbtest.One, quick.URL, dbtest.Two)
	for _, hook := range strings.Split(s.text("select string_agg(id::text, ',') from webhooks"), ",") { // a seal belongs to its row
		_, sealed, err := newSecret(s.SecretKey, uuid.MustParse(hook))
		if err != nil {
			t.Fatal(err)
		}
		s.exec("update webhooks set secret_sealed = $2 where id = $1", hook, sealed)
	}
	s.exec(`insert into events (workspace_id, seq, kind, audience, project_id, actor_id, via) select $1, 1000 + p * 100 + n, 'task.created', 'project', t.id('many' || p), t.id('owner'), 'web' from generate_series(1, 2) p, generate_series(1, 50) n`, dbtest.One)
	s.exec(`insert into webhook_deliveries (workspace_id, webhook_id, event_seq, event_kind, state) select e.workspace_id, w.id, e.seq, e.kind, 'waiting' from webhooks w join events e on e.project_id = w.project_id and e.seq > 1000`)
	ctx, stop := context.WithCancel(t.Context())
	ended := make(chan struct{})
	go func() { s.Run(ctx); close(ended) }()
	defer func() { stop(); <-ended }()
	time.Sleep(2 * time.Second) // the slow ones have taken what they can get

	if got := s.text("select count(*) from webhook_deliveries where state = 'waiting' and next_at > now()"); got != "10" {
		t.Errorf("one workspace has %s messages under way", got)
	}
	arrives := func(where string, within time.Duration) {
		t.Helper()
		begin := time.Now()
		for len(quick.take()) == 0 {
			if time.Since(begin) > within {
				t.Errorf("the quick receiver %s has heard nothing for %s", where, within)
				return
			}
			time.Sleep(20 * time.Millisecond)
		}
		t.Logf("the quick receiver %s heard it after %s", where, time.Since(begin))
	}
	s.exec("insert into events (workspace_id, seq, kind, audience, project_id, via) select workspace_id, 5000, 'project.updated', 'project', id, 'web' from projects where workspace_id = $1 and visibility = 'workspace' and deleted_at is null limit 1", dbtest.Two)
	s.exec("insert into webhook_deliveries (workspace_id, webhook_id, event_seq, event_kind, state) values ($1, t.id('elsewhere'), 5000, 'project.updated', 'waiting')", dbtest.Two)
	arrives("in another workspace", 3*time.Second)
	s.task("open", "for the quick one")
	arrives("beside them", 12*time.Second) // nobody knows yet who is slow, so each has its turn
	for range 2 {
		s.task("open", "for the quick one")
		arrives("beside them, now that the others are known", 5*time.Second)
	}
}

// After the installation has another key, the old secret is lost. A new one has to be enough.
func TestNewSecretAfterAnotherKey(t *testing.T) {
	s, r := newSpace(t, "hooks_key"), newReceiver(t)
	hook, _ := s.add("owner", nil, r.URL, "task.created")
	s.SecretKey = bytes.Repeat([]byte{9}, 32)
	s.task("open", "x")
	s.send()
	if got := s.states(); got != "task.created waiting 1 - sealed" {
		t.Fatal(got)
	}
	var secret string
	s.as("owner", func(ctx context.Context, tx *db.Tx, by feed.Origin) (err error) {
		secret, err = s.ChangeSecret(ctx, tx, by, hook)
		return err
	})
	s.later(time.Hour)
	s.send()
	if all := r.take(); len(all) != 1 {
		t.Errorf("%d messages: %s", len(all), s.states())
	} else if err := verify(t, all[0], secret); err != nil {
		t.Error(err)
	}
}

// Switching off has the webhook and then needs the counter of the events. A change has the counter and then needs the webhook.
func TestSwitchedOffDuringAChange(t *testing.T) {
	s, r := newSpace(t, "hooks_off_change"), newReceiver(t)
	s.add("owner", nil, r.URL, "task.created")
	s.task("open", "x")
	s.exec("update webhooks set failing_since = now() - interval '4 days'")
	r.answers(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusInternalServerError) })
	delivery := uuid.MustParse(s.text("select id from webhook_deliveries"))
	locked, ended := make(chan struct{}), make(chan error, 1)
	go func() {
		ended <- s.try("owner", func(ctx context.Context, tx *db.Tx, by feed.Origin) error {
			defer func() {
				select {
				case <-locked:
				default:
					close(locked)
				}
			}()
			if err := feed.Add(ctx, tx, by, feed.CommentCreated{Project: id("open"), Task: id("topen"), Comment: uuid.New()}); err != nil {
				return err
			}
			close(locked)
			for end := time.Now().Add(10 * time.Second); s.text("select count(*) from pg_locks where not granted") == "0" && time.Now().Before(end); {
				time.Sleep(10 * time.Millisecond)
			}
			_, event, err := tasks.Create(ctx, tx, id("open"), tasks.Change{Title: new("y")})
			if err != nil {
				return err
			}
			return feed.Add(ctx, tx, by, event)
		})
	}()
	<-locked
	s.deliver(t.Context(), delivery)
	if err := <-ended; err != nil {
		t.Errorf("the change of a person: %v", err)
	}
	if got := s.text("select enabled from webhooks"); got != "false" {
		t.Error("the webhook was not switched off, because the two waited for each other")
	}
}

// What waits ends together with the webhook, not one by one for hours. It can be sent again.
func TestWaitingEndsWithTheWebhook(t *testing.T) {
	s, r := newSpace(t, "hooks_rest"), newReceiver(t)
	hook, _ := s.add("owner", nil, r.URL, "task.created")
	change := func(on bool) {
		s.as("owner", func(ctx context.Context, tx *db.Tx, by feed.Origin) error {
			return Change(ctx, tx, by, hook, Wish{Enabled: &on})
		})
	}
	three := func() {
		for range 3 {
			s.task("open", "x")
		}
	}
	three()
	change(false)
	if got := s.text("select string_agg(concat_ws(' ', state, problem, finished_at is null), ', ') from webhook_deliveries"); got != "failed off f, failed off f, failed off f" {
		t.Error(got)
	}
	s.exec("delete from webhook_deliveries")
	change(true)
	three()
	s.exec("update webhooks set failing_since = now() - interval '4 days'")
	r.answers(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusInternalServerError) })
	s.deliver(t.Context(), uuid.MustParse(s.text("select id from webhook_deliveries order by id limit 1")))
	if got := s.text("select count(*) from webhook_deliveries where state = 'failed' and finished_at is not null"); got != "3" {
		t.Errorf("switched off by the server: %s", s.states())
	}
}

// One change can have events of two projects, for example when tasks move.
func TestEachHearsItsOwn(t *testing.T) {
	s := newSpace(t, "hooks_own")
	open, look := id("open"), id("look")
	names := map[string]uuid.UUID{}
	names["open"], _ = s.add("owner", &open, "https://x.test", "comment.created")
	names["look"], _ = s.add("owner", &look, "https://x.test", "comment.created")
	names["all"], _ = s.add("owner", nil, "https://x.test", "comment.created")
	s.as("owner", func(ctx context.Context, tx *db.Tx, by feed.Origin) error {
		return feed.Add(ctx, tx, by, feed.CommentCreated{Project: open, Task: id("topen"), Comment: uuid.New()}, feed.CommentCreated{Project: look, Task: id("tlook"), Comment: uuid.New()})
	})
	s.as("owner", func(ctx context.Context, tx *db.Tx, by feed.Origin) error { return Test(ctx, tx, by, names["open"]) })
	for name, want := range map[string]string{"open": "open comment.created, open webhook.tested", "look": "look comment.created", "all": "look comment.created, open comment.created"} {
		if got := s.text("select string_agg(p.name || ' ' || e.kind, ', ' order by p.name, e.kind) from webhook_deliveries d join events e on e.workspace_id = d.workspace_id and e.seq = d.event_seq join projects p on p.id = e.project_id where d.webhook_id = $1", names[name]); got != want {
			t.Errorf("%s hears %q, want %q", name, got, want)
		}
	}
}

// What is deleted for good takes its events with it.
func TestMessageWithoutEvent(t *testing.T) {
	s, r := newSpace(t, "hooks_event_gone"), newReceiver(t)
	s.add("owner", nil, r.URL, "task.created")
	s.task("open", "gone")
	s.exec("delete from events where task_id = (select id from tasks where title = 'gone') and not is_audit") // as DeleteHistoryOfTasks
	s.deliver(t.Context(), uuid.MustParse(s.text("select id from webhook_deliveries")))
	if got := s.states(); got != "task.created failed 0 - hidden" || len(r.take()) != 0 {
		t.Error(got)
	}
}

// Who comes first when there are more webhooks than places: whose turn was the longest ago, in all workspaces. Whoever makes
// a new one gets no better place by that.
func TestWhoseTurn(t *testing.T) {
	s := newSpace(t, "hooks_turn")
	s.exec("insert into workspaces (id, name, slug) select t.id('crowd' || n), 'crowd', 'crowd' || n from generate_series(1, 60) n")
	s.exec("insert into workspace_members (workspace_id, user_id, role) select id, t.id('both'), 'owner' from workspaces where name = 'crowd'")
	s.exec("insert into webhooks (workspace_id, url, secret_sealed, event_kinds, created_by) select id, 'https://x.test', 'x', '{task.created}', case when name = 'crowd' then t.id('both') else t.id('owner') end from workspaces where name = 'crowd' or id = $1", dbtest.One)
	s.exec("insert into webhook_deliveries (workspace_id, webhook_id, event_seq, event_kind, state) select workspace_id, id, 1, 'task.created', 'waiting' from webhooks")
	s.exec("insert into webhooks (id, workspace_id, url, secret_sealed, event_kinds, created_by, turn_at) values (t.id('known'), $1, 'https://x.test', 'x', '{task.created}', t.id('owner'), now() - interval '1 minute')", dbtest.One)
	s.exec("insert into webhook_deliveries (workspace_id, webhook_id, event_seq, event_kind, state) values ($1, t.id('known'), 1, 'task.created', 'waiting')", dbtest.One)
	if err := s.DB.Work(t.Context(), func(tx *db.Tx) error {
		due, err := tx.DueDeliveries(t.Context(), gen.DueDeliveriesParams{Now: time.Now(), Most: 50})
		if err == nil && (len(due) != 50 || due[0].WebhookID != id("known")) {
			t.Errorf("%d messages, and the first is not of the webhook that has waited longest", len(due))
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
}

// A message that is under way while somebody switches the webhook off does not wait for the day on which it is on again.
func TestSwitchedOffWhileSending(t *testing.T) {
	s, r := newSpace(t, "hooks_off_sending"), newReceiver(t)
	hook, _ := s.add("owner", nil, r.URL, "task.created")
	s.task("open", "x")
	r.answers(func(w http.ResponseWriter, _ *http.Request) {
		if err := s.try("owner", func(ctx context.Context, tx *db.Tx, by feed.Origin) error {
			return Change(ctx, tx, by, hook, Wish{Enabled: new(false)})
		}); err != nil {
			t.Error(err)
		}
		w.WriteHeader(http.StatusInternalServerError)
	})
	s.deliver(t.Context(), uuid.MustParse(s.text("select id from webhook_deliveries")))
	if got := s.states(); got != "task.created failed 1 500 refused" {
		t.Error(got)
	}
}

// What note_deliveries writes at once is the same as asking webhook_hears for each webhook and each event.
func TestSameAsEachPair(t *testing.T) {
	s := newSpace(t, "hooks_pairs")
	kinds := append([]string{"webhook.tested", "access.changed", "token.created"}, feed.ForWebhooks...)
	s.exec("insert into webhooks (workspace_id, project_id, url, secret_sealed, event_kinds, enabled, created_by) select p.workspace_id, p.id, 'https://x.test', 'x', $1::text[], is_on, p.created_by from projects p, unnest(array[true, false]) is_on", kinds)
	s.exec("insert into webhooks (workspace_id, url, secret_sealed, event_kinds, enabled, created_by) select distinct on (w.workspace_id, is_on) w.workspace_id, 'https://x.test', 'x', $1::text[], is_on, w.created_by from webhooks w, unnest(array[true, false]) is_on", kinds)
	s.exec("begin")
	s.exec(`insert into events (workspace_id, seq, kind, audience, project_id, subject_id, is_audit, via, data)
		select x.workspace_id, 10000 + row_number() over (), x.kind, x.audience, x.project_id, x.subject_id, x.audience = 'admins', 'web', x.data from (
			select w.id as workspace_id, k as kind, a as audience, p.id as project_id, null::uuid as subject_id,
				case when k in ('task.linked', 'task.unlinked') then jsonb_build_object('other_task_id', o.id) else '{}' end as data
			from workspaces w cross join unnest($1::text[]) k cross join unnest(array['project', 'workspace', 'admins']) a
			cross join lateral (select id from projects where workspace_id = w.id union all select null) p left join tasks o on k in ('task.linked', 'task.unlinked') and o.workspace_id = w.id and o.number = 1
			where k <> 'webhook.tested' and (a <> 'project' or p.id is not null)
			union all select w.id, k, 'members', null, null, '{}' from workspaces w, unnest($1::text[]) k where k like 'member.%' or k like 'task.%'
			union all select h.workspace_id, 'webhook.tested', 'admins', h.project_id, h.id, '{}' from webhooks h) x`, kinds)
	s.exec("select app.note_deliveries(id, 10000, 100000) from workspaces")
	const pairs = `select w.id, e.seq from events e join webhooks w on w.workspace_id = e.workspace_id where e.seq > 9999 and (e.kind = 'webhook.tested' or w.enabled and e.kind = any (w.event_kinds)) and app.webhook_hears(w.id, w.project_id, e)`
	t.Logf("%s events, %s webhooks, %s messages", s.text("select count(*) from events where seq > 9999"), s.text("select count(*) from webhooks"), s.text("select count(*) from webhook_deliveries"))
	if more := s.text("select count(*) from (select webhook_id, event_seq from webhook_deliveries except " + pairs + ") x"); more != "0" {
		t.Errorf("%s messages too many", more)
	}
	if fewer := s.text("select count(*) from (" + pairs + " except select webhook_id, event_seq from webhook_deliveries) x"); fewer != "0" {
		t.Errorf("%s messages are missing", fewer)
	}
	s.exec("rollback")
}
