package jobs

import (
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/riverqueue/river"

	"github.com/KevinPanchal2444/taskpro/server/internal/db/dbtest"
	"github.com/KevinPanchal2444/taskpro/server/internal/tasks"
)

// A task with more subtasks than one batch, some of which went to the bin earlier, and one that is restored in time.
func TestOneTaskIsPurged(t *testing.T) {
	c, exec, text, _ := cleaned(t, "purge_tasks")
	topen := "'" + dbtest.ID("topen") + "'"
	purge := func() error {
		return (&purger{database: c.database}).Work(t.Context(), &river.Job[tasks.Purge]{Args: tasks.Purge{Task: uuid.MustParse(dbtest.ID("topen")),
			Workspace: uuid.MustParse(dbtest.One), Person: uuid.MustParse(dbtest.ID("pman")), Via: "web"}})
	}
	exec(`insert into tasks (workspace_id, project_id, number, type_id, status_id, title, rank, created_by, parent_id)
		select workspace_id, project_id, 100 + n, type_id, status_id, 'part', 'V', created_by, id from tasks, generate_series(1, 1200) n where id = ` + topen)
	exec("update tasks set parent_id = (select id from tasks where number = 101 and title = 'part') where number between 102 and 110 and title = 'part'")
	before := text("select count(*) from tasks")

	// Alive again before the job came.
	if none, ok := errors.AsType[notNeeded](purge()); !ok {
		t.Error("purged what is not in the bin", none)
	}
	if after := text("select count(*) from tasks"); after != before {
		t.Fatalf("%s tasks, before it were %s", after, before)
	}

	exec("update tasks set deleted_at = now() where number = 150 and title = 'part'")
	time.Sleep(time.Millisecond)
	exec("update tasks set deleted_at = now() where id = " + topen + " or title = 'part'")
	if err := purge(); err != nil {
		t.Fatal(err)
	}
	for sql, want := range map[string]string{
		"select count(*) from tasks where id = " + topen + " or title = 'part'": "0",
		"select count(*) from tasks where title = 'second'":                     text("select count(*) from projects"),
		"select count(*) from comments where task_id = " + topen:                "0",
		"select string_agg(concat_ws(' ', kind, audience, is_audit, via, u.name, data), ',') from events e left join auth.users u on u.id = e.actor_id where task_id = " + topen: `task.purged project t web pman {"key": "` +
			text("select key || '-1' from projects where id = '"+dbtest.ID("open")+"'") + `"}`,
		"select count(*) from events where kind = 'task.purged' and is_audit":                                          "1201",
		"select concat_ws(' ', project_id, deleted_at is not null) from files where id = '" + dbtest.ID("fopen") + "'": "t",
	} {
		if got := text(sql); got != want {
			t.Errorf("%s: got %s, want %s", sql, got, want)
		}
	}
	if _, ok := errors.AsType[notNeeded](purge()); !ok {
		t.Error("the same job again found something")
	}
}
