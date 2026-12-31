package jobs

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"

	"github.com/KevinPanchal2444/taskpro/server/internal/db/dbtest"
	"github.com/KevinPanchal2444/taskpro/server/internal/imports"
)

// An import that never ends must not begin anew each day.
func TestImportThatTakesTooLong(t *testing.T) {
	w := newInboxes(t, "jobs_import_late")
	w.exec("insert into imports (id, workspace_id, source, state, run, started_by, created_by) values (t.id('late'), (select id from workspaces where id = t.id('one')), 'jira', 'running', 3, t.id('owner'), t.id('owner'))")
	late, cancel := context.WithTimeout(t.Context(), 0)
	defer cancel()
	job := &river.Job[imports.Run]{JobRow: &rivertype.JobRow{Attempt: 1}, Args: imports.Run{Import: uuid.MustParse(dbtest.ID("late")), Number: 3}}
	err := (&importer{imports: &imports.Service{DB: w.d}}).Work(late, job)
	if f, ok := errors.AsType[fault](err); !ok || !f.final {
		t.Errorf("the job is not given up: %v", err)
	}
	if got := w.text("select state || ' ' || problem from imports where id = t.id('late')"); got != "failed too_long" {
		t.Error(got)
	}
}
