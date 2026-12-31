package jobs

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"

	"github.com/KevinPanchal2444/taskpro/server/internal/db/dbtest"
	"github.com/KevinPanchal2444/taskpro/server/internal/exports"
	"github.com/KevinPanchal2444/taskpro/server/internal/files"
	"github.com/KevinPanchal2444/taskpro/server/internal/storage"
)

func TestExportThatIsStopped(t *testing.T) {
	w := newInboxes(t, "jobs_export")
	w.exec("delete from exports; insert into exports (id, workspace_id, user_id, kind) values (t.id('x'), t.id('one'), t.id('owner'), 'workspace')")
	id := uuid.MustParse(dbtest.ID("x"))
	state := func() string {
		t.Helper()
		return w.text("select concat_ws(' ', state, problem, tries, (select count(*) from river.river_job where kind = 'run_export')) from exports")
	}
	service := &exports.Service{DB: w.d}
	resume := func() {
		t.Helper()
		if err := service.Resume(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	attempt := func(ctx context.Context, n int) error {
		return (&exporter{exports: service}).Work(ctx, &river.Job[exports.Run]{JobRow: &rivertype.JobRow{Attempt: n}, Args: exports.Run{Export: id}})
	}
	if resume(); state() != "waiting 0 0" {
		t.Error("one that waits for its turn:", state())
	}
	// The server was killed. The next job may wait as long as it must.
	w.exec("update exports set state = 'running', tries = 1, beat_at = now() - interval '6 minutes'")
	resume()
	if resume(); state() != "running 1 1" {
		t.Error("one that was silent:", state())
	}
	w.exec("update exports set tries = 5, beat_at = now() - interval '6 minutes'")
	if resume(); state() != "failed stopped_often 5 1" {
		t.Error("one that brings the server down:", state())
	}

	// The disk cannot be written.
	place := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(place, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	service.Files = storage.NewFolder(place)
	w.exec("update exports set state = 'waiting', problem = null, tries = 0")
	if err := attempt(t.Context(), 1); err == nil || state() != "running 1 1" {
		t.Errorf("the first try: %v, %s", err, state())
	}
	if f, ok := errors.AsType[fault](attempt(t.Context(), exportTries)); !ok || !f.final || state() != "failed internal 3 1" {
		t.Error("the last try:", state())
	}
	late, cancel := context.WithTimeout(t.Context(), 0)
	defer cancel()
	w.exec("update exports set state = 'waiting', problem = null, tries = 0")
	if err := attempt(late, 1); err == nil || state() != "failed too_long 1 1" {
		t.Errorf("one that takes a day: %v, %s", err, state())
	}
}

func TestOldExportsLeaveTheStorage(t *testing.T) {
	c, exec, text, _ := cleaned(t, "clean_exports")
	if err := files.Store(t.Context(), c.contents, "archive", []byte("x")); err != nil {
		t.Fatal(err)
	}
	exec("delete from exports; insert into exports (workspace_id, user_id, kind, state, storage_key, expires_at) values (t.id('one'), t.id('owner'), 'workspace', 'finished', 'archive', now() + interval '7 days')")
	for _, step := range []struct {
		days  int
		there bool
	}{{6, true}, {8, false}} {
		if err := c.clean(t.Context(), time.Now().AddDate(0, 0, step.days)); err != nil {
			t.Fatal(err)
		}
		_, err := c.contents.Head(t.Context(), "archive")
		if (err == nil) != step.there || (text("select count(*) from exports") == "1") != step.there {
			t.Errorf("after %d days: %v", step.days, err)
		}
	}
}
