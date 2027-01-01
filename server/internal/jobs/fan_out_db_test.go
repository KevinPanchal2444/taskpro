package jobs

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/riverqueue/river"

	"github.com/KevinPanchal2444/taskpro/server/internal/db"
	"github.com/KevinPanchal2444/taskpro/server/internal/db/dbtest"
	"github.com/KevinPanchal2444/taskpro/server/internal/feed"
	"github.com/KevinPanchal2444/taskpro/server/internal/projects"
	"github.com/KevinPanchal2444/taskpro/server/internal/tasks"
	"github.com/KevinPanchal2444/taskpro/server/internal/workspaces"
)

// inboxes lets people work in the workspace One, and says who was told what after the jobs have run.
type inboxes struct {
	t    *testing.T
	d    *db.DB
	exec func(string)
	text func(string) string
	job  string // the newest that has run
	seen string // the newest entry that was looked at
}

func newInboxes(t *testing.T, name string) *inboxes {
	c, exec, text, _ := cleaned(t, name)
	exec("delete from notifications; delete from task_watchers")
	return &inboxes{t, c.database, exec, text, "0", uuid.Nil.String()}
}

func id(name string) uuid.UUID { return uuid.MustParse(dbtest.ID(name)) }

func (b *inboxes) as(who string, do func(context.Context, *db.Tx, feed.Origin) error) {
	b.t.Helper()
	workspace := uuid.MustParse(dbtest.One)
	if err := b.d.Change(b.t.Context(), db.Who{User: id(who), Workspace: workspace}, func(tx *db.Tx) error {
		return do(b.t.Context(), tx, feed.Origin{Workspace: workspace, Via: "web"})
	}); err != nil {
		b.t.Fatalf("%s: %v", who, err)
	}
}

func (b *inboxes) comment(who, task, body string) {
	b.t.Helper()
	b.as(who, func(ctx context.Context, tx *db.Tx, by feed.Origin) error {
		_, err := tasks.AddComment(ctx, tx, by, id(task), body, nil)
		return err
	})
}

func (b *inboxes) change(who string, c tasks.Change, many ...string) {
	b.t.Helper()
	b.as(who, func(ctx context.Context, tx *db.Tx, by feed.Origin) error {
		var all []tasks.One
		for _, name := range many {
			all = append(all, tasks.One{ID: id(name)})
		}
		by.Many = len(all) > 1
		_, events, err := tasks.ChangeMany(ctx, tx, all, c)
		if err != nil {
			return err
		}
		return feed.Add(ctx, tx, by, events...)
	})
}

// told runs the jobs that wait, each of them twice, and gives what is new.
func (b *inboxes) told() string {
	b.t.Helper()
	var waiting []feed.FanOut
	if err := json.Unmarshal([]byte(b.text("select coalesce(json_agg(args order by id), '[]') from river.river_job where kind = 'fan_out' and id > "+b.job)), &waiting); err != nil {
		b.t.Fatal(err)
	}
	b.job = b.text("select max(id) from river.river_job")
	for range 2 {
		for _, job := range waiting {
			if err := (&teller{database: b.d}).Work(b.t.Context(), &river.Job[feed.FanOut]{Args: job}); err != nil {
				b.t.Fatal(err)
			}
		}
	}
	news := b.text(`select string_agg(concat_ws(' ', u.name, n.kind, t.title, case when n.tasks > 1 then n.tasks end), ', ' order by u.name, n.id)
		from notifications n join auth.users u on u.id = n.user_id left join tasks t on t.id = n.task_id where n.id > '` + b.seen + `'`)
	events := b.text(`select count(*) from events e where kind = 'notification.created' and audience = 'person' and actor_id is null
		and exists (select from notifications n where n.id = e.subject_id and n.user_id = e.person_id and n.id > '` + b.seen + `')`)
	if n := b.text("select count(*) from notifications where id > '" + b.seen + "'"); n != events {
		b.t.Errorf("%s entries, but %s events", n, events)
	}
	if news != "" {
		b.seen = b.text("select id from notifications order by id desc limit 1")
	}
	return news
}

func (b *inboxes) want(what, news string) {
	b.t.Helper()
	if got := b.told(); got != news {
		b.t.Errorf("%s:\n got %s\nwant %s", what, got, news)
	}
}

// later lets time pass, so that the next change is not taken together with the last one.
func (b *inboxes) later() {
	b.exec("update notifications set created_at = created_at - interval '6 minutes'")
}

func mentions(who string) string { return "[@](user:" + dbtest.ID(who) + ")" }

func TestWhoIsTold(t *testing.T) {
	b := newInboxes(t, "fan_out")
	to := func(who string) tasks.Optional[uuid.UUID] {
		return tasks.Optional[uuid.UUID]{Is: true, Value: new(id(who))}
	}

	b.comment("member", "topen", "First "+mentions("member")+mentions("admin"))
	b.want("nobody is told of what they did, and a mentioned person needs not watch", "admin mentioned secret plan open")
	b.comment("member2", "topen", "Second")
	b.want("who has commented watches", "member commented secret plan open")
	b.comment("member2", "topen", "Third")
	b.change("member2", tasks.Change{Status: new(id("dopen"))}, "topen")
	b.want("several changes within five minutes make one entry", "")
	b.exec("update notifications set read_at = now()")
	b.comment("member2", "topen", "Fourth")
	b.want("but not after it was read", "member commented secret plan open")
	b.later()
	b.change("member", tasks.Change{Status: new(id("sopen"))}, "topen")
	b.want("a new status", "member2 status_changed secret plan open")

	b.as("member", func(ctx context.Context, tx *db.Tx, _ feed.Origin) error {
		return tasks.StopWatching(ctx, tx, id("topen"))
	})
	b.later()
	b.comment("member", "topen", "Fifth")
	b.comment("member2", "topen", "Sixth")
	b.want("a further comment does not switch watching on again", "member2 commented secret plan open")
	b.change("member2", tasks.Change{Assignee: to("member")}, "topen")
	b.comment("member2", "topen", "Seventh "+mentions("member"))
	b.want("who has stopped still hears of a mention and of being given the task", "member assigned secret plan open, member mentioned secret plan open")

	b.change("member2", tasks.Change{Assignee: to("member2")}, "uopen")
	b.want("who takes a task needs no message", "")
	b.change("member", tasks.Change{Assignee: to("member2"), Priority: new(int16(2))}, "topen", "uopen")
	b.want("of many tasks at once only new assignees hear, and only of those that are new for them", "member2 assigned secret plan open")
	b.change("member2", tasks.Change{Assignee: to("admin"), Status: new(id("dopen"))}, "topen", "uopen")
	b.want("and once of all together", "admin assigned 2")
	b.later()
	b.change("member2", tasks.Change{Assignee: to("member")}, "uopen")
	b.change("member2", tasks.Change{Assignee: to("admin")}, "uopen")
	b.want("nobody hears of a task that has gone on to somebody else before the job runs", "admin assigned second")

	b.as("member", func(ctx context.Context, tx *db.Tx, by feed.Origin) error {
		_, event, err := tasks.Create(ctx, tx, id("open"), tasks.Change{Title: new("New"), Description: new(mentions("admin") + mentions("member2")), Assignee: to("member2")})
		if err != nil {
			return err
		}
		return feed.Add(ctx, tx, by, event)
	})
	b.want("a new task tells each person once", "admin mentioned New, member2 mentioned New")
	b.as("pman", func(ctx context.Context, tx *db.Tx, by feed.Origin) error {
		return projects.SetRole(ctx, tx, workspaces.Actor{User: id("pman"), Origin: by}, id("priv"), id("member2"), workspaces.Wish{Role: "viewer"})
	})
	b.want("somebody new in a project", "member2 added_to_project")
}

// What counts is what somebody may see when the job runs, not when the comment was written.
func TestNobodyIsToldOfWhatTheyCannotSee(t *testing.T) {
	b := newInboxes(t, "fan_out_rights")
	b.exec("insert into task_watchers (workspace_id, project_id, task_id, user_id) select workspace_id, project_id, id, t.id(who) from tasks, unnest(array['pman', 'pcom', 'owner', 'gone']) who where id = t.id('tpriv')")
	b.comment("pman", "tpriv", mentions("member")+mentions("pcom")+mentions("other"))
	b.exec("delete from project_members where project_id = t.id('priv') and user_id = t.id('pcom')")
	b.want("those who are not in the project, or no longer", "")
	b.exec("insert into project_members (workspace_id, project_id, user_id, role) values (t.id('one'), t.id('priv'), t.id('pcom'), 'viewer')")
	b.comment("pman", "tpriv", "Again")
	b.want("back in it", "pcom commented secret plan priv")
	b.comment("pman", "tpriv", mentions("pcom"))
	b.exec("update tasks set deleted_at = now() where id = t.id('tpriv')")
	b.want("a task in the bin", "")
}

// The job runs after the request. Meanwhile the task can have gone where some of the watchers cannot follow.
func TestToldAfterATransfer(t *testing.T) {
	b := newInboxes(t, "fan_out_transfer")
	b.exec("insert into task_watchers (workspace_id, project_id, task_id, user_id) select workspace_id, project_id, id, unnest(array[t.id('member'), t.id('pcon')]) from tasks where id = t.id('topen')")
	b.comment("member2", "topen", "New")
	b.as("pman", func(ctx context.Context, tx *db.Tx, by feed.Origin) error {
		_, events, err := tasks.Transfer(ctx, tx, []tasks.One{{ID: id("topen")}}, tasks.Destination{Project: id("priv")})
		if err != nil {
			return err
		}
		return feed.Add(ctx, tx, by, events...)
	})
	b.want("only who sees the task where it is now", "pcon commented secret plan open")
}

func TestTwoHundredWatchers(t *testing.T) {
	b := newInboxes(t, "fan_out_many")
	b.exec(`insert into auth.users (id, email, name) select t.id('many ' || n), 'many' || n || '@x.test', 'Many ' || n from generate_series(1, 200) n;
		insert into workspace_members (workspace_id, user_id, role) select t.id('one'), t.id('many ' || n), 'member' from generate_series(1, 200) n`)
	took := func(task string) time.Duration {
		best := time.Hour
		for range 5 {
			begun := time.Now()
			b.comment("member", task, "Text")
			best = min(best, time.Since(begun))
		}
		return best
	}
	usual := took("uopen")
	b.exec("insert into task_watchers (workspace_id, project_id, task_id, user_id) select t.id('one'), t.id('open'), t.id('topen'), t.id('many ' || n) from generate_series(1, 200) n")
	watched := took("topen")
	begun := time.Now()
	if n := strings.Count(b.told(), "commented"); n != 200 {
		t.Errorf("%d people were told", n)
	}
	t.Log("a comment took", usual, "without watchers and", watched, "with 200; all jobs, twice,", time.Since(begun))
	if watched > 3*usual+20*time.Millisecond {
		t.Errorf("a comment took %v with 200 watchers and %v without", watched, usual)
	}
}

// Two jobs about one task at the same moment do not tell anybody twice.
func TestJobsAboutOneTaskTakeTurns(t *testing.T) {
	b := newInboxes(t, "fan_out_turns")
	b.exec("insert into task_watchers (workspace_id, project_id, task_id, user_id) values (t.id('one'), t.id('open'), t.id('topen'), t.id('member'))")
	for round := range 5 {
		b.exec("delete from notifications")
		var waiting []feed.FanOut
		for range 4 {
			b.comment("member2", "topen", "Text")
			var job feed.FanOut
			if err := json.Unmarshal([]byte(b.text("select args from river.river_job where kind = 'fan_out' order by id desc limit 1")), &job); err != nil {
				t.Fatal(err)
			}
			waiting = append(waiting, job)
		}
		ends := make(chan error, len(waiting))
		for _, job := range waiting {
			go func() { ends <- (&teller{database: b.d}).Work(t.Context(), &river.Job[feed.FanOut]{Args: job}) }()
		}
		for range waiting {
			if err := <-ends; err != nil {
				t.Fatal(err)
			}
		}
		if n := b.text("select count(*) from notifications"); n != "1" {
			t.Errorf("round %d: told %s times", round, n)
		}
	}
}
