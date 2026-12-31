package jobs

import (
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/riverqueue/river"

	"github.com/KevinPanchal2444/taskpro/server/internal/mail"
)

// clock lets the two jobs run at a time of its own, and gives the mails that they queue.
type clock struct {
	*inboxes
	now  time.Time
	last string // the newest job for a mail that was looked at
}

func (c *clock) unread() []uuid.UUID {
	c.t.Helper()
	w := &unreadMailer{database: c.d, hasServer: true, now: func() time.Time { return c.now }}
	if err := w.Work(c.t.Context(), nil); err != nil {
		c.t.Fatal(err)
	}
	var queued []struct {
		Job  int64
		Mail mail.Job
	}
	if err := json.Unmarshal([]byte(c.text("select coalesce(json_agg(json_build_object('Job', id, 'Mail', args) order by id), '[]') from river.river_job where kind = 'send_mail' and id > "+c.last)), &queued); err != nil {
		c.t.Fatal(err)
	}
	var ids []uuid.UUID
	for _, q := range queued {
		if q.Mail.Mail != mail.Unread {
			c.t.Errorf("a mail of the kind %s", q.Mail.Mail)
		}
		ids, c.last = append(ids, q.Mail.ID), fmt.Sprint(q.Job)
	}
	return ids
}

func (c *clock) remind() {
	c.t.Helper()
	if err := (&reminder{database: c.d, now: func() time.Time { return c.now }}).Work(c.t.Context(), &river.Job[dueReminders]{}); err != nil {
		c.t.Fatal(err)
	}
}

// open is the mail as it would go out now, or why it does not.
func (c *clock) open(id uuid.UUID) (mail.Mail, string) {
	c.t.Helper()
	m, _, err := (&sendMail{database: c.d, secretKey: secretKey}).load(c.t.Context(), mail.Job{Mail: mail.Unread, ID: id})
	if reason, ok := errors.AsType[notNeeded](err); ok {
		return m, string(reason)
	}
	if err != nil {
		c.t.Fatal(err)
	}
	return m, ""
}

func newClock(t *testing.T, name string, now time.Time) *clock {
	c := &clock{newInboxes(t, name), now.UTC(), "0"}
	c.exec("update tasks set due_date = null; delete from river.river_job")
	return c
}

// news puts something into an inbox at the time of the clock.
func (c *clock) news(who, kind, task string) {
	c.t.Helper()
	c.exec(fmt.Sprintf(`insert into notifications (workspace_id, user_id, kind, project_id, task_id, actor_id, dedupe_key, created_at)
		select t.workspace_id, t.id('%s'), '%s', t.project_id, t.id, t.id('owner'), gen_random_uuid(), '%s' from tasks t where t.id = t.id('%s')`, who, kind, c.now.Format(time.RFC3339), task))
}

func (c *clock) read(who string) {
	c.exec(fmt.Sprintf("update notifications set read_at = '%s' where user_id = t.id('%s') and read_at is null", c.now.Format(time.RFC3339), who))
}

// mails says what they tell: the person, and in the order of the mail the news.
func (c *clock) mails() string {
	c.t.Helper()
	var all []string
	for _, id := range c.unread() {
		m, reason := c.open(id)
		line := strings.TrimSuffix(m.To, "@x.test") + ":" + reason
		for _, n := range m.News {
			line += " " + n.What
		}
		all = append(all, line)
	}
	slices.Sort(all)
	return strings.Join(all, ", ")
}

func (c *clock) wantMails(what, mails string) {
	c.t.Helper()
	if got := c.mails(); got != mails {
		c.t.Errorf("%s:\n got %s\nwant %s", what, got, mails)
	}
}

func TestMailsAboutNews(t *testing.T) {
	c := newClock(t, "news", time.Date(2027, 3, 1, 9, 0, 0, 0, time.UTC))
	pass := func(minutes int) { c.now = c.now.Add(time.Duration(minutes) * time.Minute) }

	c.news("member", "mentioned", "topen")
	pass(9)
	c.news("member", "commented", "topen")
	c.wantMails("nine minutes are too few", "")
	pass(1)
	c.wantMails("everything goes out together, the newest first", "member: commented mentioned")
	c.wantMails("a second run", "")
	pass(60)
	c.wantMails("an hour later", "")

	c.news("member", "status_changed", "topen")
	pass(11)
	c.wantMails("nobody gets a mail about a new status without wishing for it", "")
	if got := c.text("select count(*) from notifications where emailed_at is null"); got != "0" {
		t.Errorf("%s are looked at again each time", got)
	}
	c.news("member", "status_changed", "topen")
	pass(9)
	c.news("member", "mentioned", "topen")
	pass(2)
	c.wantMails("what is not wanted hurries nothing", "")
	pass(8)
	c.wantMails("and the rest comes in its time", "member: mentioned")

	c.exec(`insert into notification_settings (workspace_id, user_id, settings) values (t.id('one'), t.id('member'), '{"mail": {"status_changed": true, "mentioned": false, "reminders": false}}')`)
	for _, kind := range []string{"status_changed", "mentioned", "assigned", "due_soon", "overdue"} {
		c.news("member", kind, "topen")
	}
	c.news("member2", "due_soon", "topen")
	pass(10)
	c.wantMails("each person as they wish", "member2: due_soon, member: assigned status_changed")

	c.news("member", "assigned", "topen")
	pass(10)
	queued := c.unread()
	c.read("member")
	if _, reason := c.open(queued[0]); len(queued) != 1 || reason != "read" {
		t.Errorf("read while the mail waited: %d mails, %q", len(queued), reason)
	}

	// What somebody may not see when the mail goes out, it does not tell.
	c.news("pcom", "commented", "tpriv")
	c.news("pcom", "assigned", "topen")
	c.news("pman", "commented", "tpriv")
	pass(10)
	queued = c.unread()
	c.exec("delete from project_members where project_id = t.id('priv') and user_id = t.id('pcom'); update tasks set title = 'New title' where id = t.id('tpriv')")
	var told []string
	for _, id := range queued {
		m, _ := c.open(id)
		for _, n := range m.News {
			told = append(told, m.To+" "+n.What+" "+n.Title)
		}
	}
	slices.Sort(told)
	if got := strings.Join(told, ", "); got != "pcom@x.test assigned secret plan open, pman@x.test commented New title" {
		t.Errorf("told %s", got)
	}
	c.exec("update tasks set deleted_at = now() where id = t.id('tpriv')")
	c.exec("update auth.users set deactivated_at = now() where id = t.id('pcom')")
	for i, id := range queued {
		if _, reason := c.open(id); reason == "" {
			t.Errorf("mail %d still goes out", i)
		}
	}

	for range mostNews + 1 {
		c.news("admin", "mentioned", "topen")
	}
	pass(10)
	if m, _ := c.open(c.unread()[0]); len(m.News) != mostNews || !m.More {
		t.Errorf("%d news in one mail, more: %t", len(m.News), m.More)
	}
	c.news("admin", "mentioned", "topen")
	pass(10)
	if err := (&unreadMailer{database: c.d, now: func() time.Time { return c.now }}).Work(t.Context(), nil); err != nil {
		t.Fatal(err)
	}
	c.wantMails("what was unread without a mail server does not go out when there is one", "")
}

func TestReminders(t *testing.T) {
	c := newClock(t, "reminders", time.Date(2027, 3, 1, 6, 45, 0, 0, time.UTC)) // 7:45 in Berlin
	c.exec(`update auth.users set timezone = 'Europe/Berlin';
		update tasks set assignee_id = null;
		update tasks set assignee_id = t.id('member2'), due_date = '2027-03-02' where id in (t.id('topen'), t.id('tpriv'))`)
	reminded := func() string {
		c.remind()
		c.remind()
		return c.text(`select string_agg(concat_ws(' ', u.name, n.kind, t.title), ', ' order by u.name, n.id) from notifications n join auth.users u on u.id = n.user_id join tasks t on t.id = n.task_id where n.created_at = '` + c.now.Format(time.RFC3339) + `'`)
	}
	at := func(what, moment, want string) {
		t.Helper()
		c.now, _ = time.Parse(time.RFC3339, moment)
		if got := reminded(); got != want {
			t.Errorf("%s:\n got %s\nwant %s", what, got, want)
		}
	}
	at("before eight", "2027-03-01T06:45:00Z", "")
	at("at eight, and only what one may see", "2027-03-01T07:00:00Z", "member2 due_soon secret plan open")
	at("on the day itself", "2027-03-02T07:00:00Z", "")
	c.exec("update tasks set due_date = '2027-03-04' where id = t.id('topen')")
	at("another day is another reminder", "2027-03-03T07:00:00Z", "member2 due_soon secret plan open")
	at("the day after, with a server that was off at eight", "2027-03-05T10:45:00Z", "member2 overdue secret plan open")
	at("not in the afternoon", "2027-03-12T11:00:00Z", "")
	at("a week later", "2027-03-13T07:00:00Z", "member2 overdue secret plan open")
	c.exec("update tasks set status_id = t.id('dopen') where id = t.id('topen')")
	at("done", "2027-03-22T07:00:00Z", "")
	c.exec("update tasks set status_id = t.id('sopen') where id = t.id('topen'); update projects set archived_at = now() where id = t.id('open')")
	at("in an archived project", "2027-03-22T07:15:00Z", "")
	if got := c.text("select concat_ws(' ', count(*), count(distinct subject_id)) from events where kind = 'notification.created'"); got != "4 4" {
		t.Errorf("events %s", got)
	}
	// An open page that misses too many events loads everything again, so many reminders of one person are one event.
	c.exec(`update projects set archived_at = null where id = t.id('open');
		insert into tasks (workspace_id, project_id, number, type_id, status_id, title, rank, created_by, assignee_id, due_date)
		select workspace_id, project_id, 1000 + n, type_id, status_id, 'one of many', 'x' || n || 'x', created_by, t.id('member2'), '2027-04-02' from tasks, generate_series(1, 20) n where id = t.id('topen')`)
	c.now = time.Date(2027, 4, 1, 7, 0, 0, 0, time.UTC)
	c.remind()
	if got := c.text("select concat_ws(' ', count(*) filter (where t.title = 'one of many'), (select count(*) - 4 from events where kind = 'notification.created')) from notifications n join tasks t on t.id = n.task_id"); got != "20 1" {
		t.Errorf("reminders and events of one morning: %s", got)
	}
}

// Fifty people for a week in which summer time begins in Berlin. A model that knows nothing of the database says for each
// five minutes which mails must go out and what they tell.
func TestAWeekOfFiftyPeople(t *testing.T) {
	begin := time.Date(2027, 3, 25, 0, 0, 0, 0, time.UTC)
	c := newClock(t, "week", begin)
	zones := []string{"Europe/Berlin", "America/New_York", "Asia/Kolkata", "Pacific/Chatham", "UTC"}
	type entry struct {
		kind   string
		at     time.Time
		read   time.Time // zero: not yet
		mailed bool
	}
	const people = 50
	who := func(i int) string { return fmt.Sprintf("p%02d", i) }
	var fill strings.Builder
	for i := range people {
		fmt.Fprintf(&fill, `insert into auth.users (id, email, name, timezone) values (t.id('%[1]s'), '%[1]s@x.test', '%[1]s', '%[2]s');
			insert into workspace_members (workspace_id, user_id, role) values (t.id('one'), t.id('%[1]s'), 'member');
			insert into tasks (id, workspace_id, project_id, number, type_id, status_id, title, rank, created_by, assignee_id, due_date)
			select t.id('t%[1]s'), workspace_id, project_id, %[3]d, type_id, status_id, 'Task of %[1]s', 'x%[1]s', created_by, t.id('%[1]s'), date '2027-03-27' + %[4]d from tasks where id = t.id('topen');`, who(i), zones[i%len(zones)], 1000+i, i%4)
	}
	c.exec(fill.String())

	random := rand.New(rand.NewPCG(1, 2))
	kinds := []string{"mentioned", "assigned", "commented", "status_changed"}
	inbox := make([][]*entry, people)
	expected, sent := 0, 0
	for step := range 7 * 24 * 12 {
		c.now = begin.Add(time.Duration(step) * 5 * time.Minute)
		// What people did since the last time: some of them read everything, and some are told something.
		for i := range people {
			if random.IntN(150) == 0 {
				c.read(who(i))
				for _, e := range inbox[i] {
					if e.read.IsZero() {
						e.read = c.now
					}
				}
			}
			for random.IntN(120) == 0 {
				kind := kinds[random.IntN(len(kinds))]
				inbox[i] = append(inbox[i], &entry{kind: kind, at: c.now})
				c.news(who(i), kind, "topen")
			}
		}
		if step%3 == 0 {
			c.remind()
			for i := range people {
				place, err := time.LoadLocation(zones[i%len(zones)])
				if err != nil {
					t.Fatal(err)
				}
				local := c.now.In(place)
				due := time.Date(2027, 3, 27+i%4, 0, 0, 0, 0, time.UTC)
				today := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, time.UTC)
				days := int(today.Sub(due).Hours() / 24)
				if local.Format("15:04") == "08:00" && (days == -1 || days == 1) {
					kind := map[int]string{-1: "due_soon", 1: "overdue"}[days]
					id := c.text(fmt.Sprintf("select string_agg(id::text, ' ') from notifications where user_id = t.id('%s') and kind = '%s'", who(i), kind))
					if _, err := uuid.Parse(id); err != nil {
						t.Fatalf("%s at %s: reminders %q", who(i), local, id)
					}
					inbox[i] = append(inbox[i], &entry{kind: kind, at: c.now})
				}
			}
		}
		want := map[string]string{}
		for i := range people {
			wanted := func(e *entry) bool { return e.read.IsZero() && !e.mailed && e.kind != "status_changed" }
			isDue := slices.ContainsFunc(inbox[i], func(e *entry) bool { return wanted(e) && c.now.Sub(e.at) >= 10*time.Minute })
			if !isDue {
				continue
			}
			var tells []string
			for _, e := range slices.Backward(inbox[i]) {
				if wanted(e) {
					tells, e.mailed = append(tells, e.kind), true
				}
			}
			want[who(i)+"@x.test"] = strings.Join(tells, " ")
		}
		expected += len(want)
		mails := c.unread()
		for _, id := range mails {
			m, reason := c.open(id)
			var tells []string
			for _, n := range m.News {
				tells = append(tells, n.What)
			}
			if got := strings.Join(tells, " "); got != want[m.To] {
				t.Fatalf("%s to %s: %q %s, wanted %q", c.now, m.To, got, reason, want[m.To])
			}
			delete(want, m.To)
			sent++
		}
		if len(want) > 0 {
			t.Fatalf("%s: no mail to %v", c.now, want)
		}
	}
	t.Logf("%d mails in a week", sent)
	if sent != expected || sent < 500 {
		t.Errorf("%d mails, wanted %d", sent, expected)
	}
	if got := c.text("select concat_ws(' ', count(*) filter (where kind = 'due_soon'), count(*) filter (where kind = 'overdue')) from notifications where task_id <> t.id('topen')"); got != "50 50" {
		t.Errorf("reminders %s", got)
	}
}

func TestTimesOfTheDay(t *testing.T) {
	next := every(15 * time.Minute).Next(time.Date(2027, 3, 1, 7, 46, 3, 0, time.UTC))
	if want := time.Date(2027, 3, 1, 8, 0, 0, 0, time.UTC); !next.Equal(want) {
		t.Errorf("next at %s", next)
	}
	where, days := morning([]string{"Pacific/Kiritimati", "UTC", "Pacific/Honolulu", "Not/There"}, time.Date(2027, 3, 1, 18, 30, 0, 0, time.UTC))
	if fmt.Sprint(where, days) != "[Pacific/Kiritimati Pacific/Honolulu] [2027-03-02 2027-03-01]" {
		t.Errorf("morning in %v on %v", where, days)
	}
}
