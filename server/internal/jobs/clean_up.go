package jobs

import (
	"context"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/riverqueue/river"

	"github.com/KevinPanchal2444/taskpro/server/internal/db"
	"github.com/KevinPanchal2444/taskpro/server/internal/db/gen"
	"github.com/KevinPanchal2444/taskpro/server/internal/feed"
	"github.com/KevinPanchal2444/taskpro/server/internal/files"
	"github.com/KevinPanchal2444/taskpro/server/internal/storage"
)

const cleanTime = time.Hour // for one night

// nightly is three o'clock on this machine.
type nightly struct{}

func (nightly) Next(now time.Time) time.Time {
	now = now.Local()
	next := time.Date(now.Year(), now.Month(), now.Day(), 3, 0, 0, 0, time.Local)
	if !next.After(now) {
		next = time.Date(now.Year(), now.Month(), now.Day()+1, 3, 0, 0, 0, time.Local)
	}
	return next
}

type cleanUp struct{}

func (cleanUp) Kind() string { return "clean_up" }

// cleaner removes what has been kept for its time. How long that is stands in db/queries/cleaning.sql.
type cleaner struct {
	river.WorkerDefaults[cleanUp]
	database *db.DB
	contents storage.Store
	log      *slog.Logger
	limit    time.Duration
}

// Timeout is longer than the limit, at which the job ends by itself and without a fault.
func (c *cleaner) Timeout(*river.Job[cleanUp]) time.Duration { return c.limit + time.Minute }

func (c *cleaner) Work(ctx context.Context, _ *river.Job[cleanUp]) error {
	return c.clean(ctx, time.Now())
}

type line struct {
	what  string
	batch func(*db.Tx, context.Context, time.Time) (int64, error)
}

// lines are what the job removes. Each function takes one batch and answers how much it took; 0 means that nothing is left.
func (c *cleaner) lines() []line {
	return []line{
		{"sessions", (*db.Tx).DeleteSessions},
		{"mailed links", (*db.Tx).DeleteEmailTokens},
		{"sign-in codes", (*db.Tx).DeleteAuthCodes},
		{"counters", (*db.Tx).DeleteThrottles},
		{"security events", (*db.Tx).DeleteSecurityEvents},
		{"addresses in the audit log", (*db.Tx).BlankAddresses},
		{"invitations", (*db.Tx).DeleteInvitations},
		{"stored answers", (*db.Tx).DeleteIdempotencyKeys},
		{"notifications", (*db.Tx).DeleteNotifications},
		{"webhook attempts", (*db.Tx).DeleteDeliveries},
		{"loose uploads", (*db.Tx).MarkLooseUploads},
		{"files of imports", (*db.Tx).ForgetImportContents},
		{"tasks", purgeTasks},
		{"projects", purgeProjects},
		{"removed files", c.forgetFiles},
		{"old exports", c.forgetExports},
		{"workspaces", purgeWorkspaces},
	}
}

// clean goes through all lines, even if one fails. It ends as soon as another one is cleaning, which then does the rest.
func (c *cleaner) clean(ctx context.Context, now time.Time) error {
	limited, cancel := context.WithTimeout(ctx, c.limit)
	defer cancel()
	var faults []string
all:
	for _, line := range c.lines() {
		for n := int64(1); n > 0; {
			var alone bool
			err := c.database.Work(limited, func(tx *db.Tx) (err error) {
				if alone, err = tx.LockCleaning(limited); err != nil || !alone {
					return err
				}
				n, err = line.batch(tx, limited, now)
				return err
			})
			switch {
			case ctx.Err() != nil:
				return ctx.Err()
			case limited.Err() != nil:
				c.log.Warn("the time for cleaning up is over; the next night goes on", "at", line.what)
				return nil
			case err != nil:
				faults = append(faults, line.what+": "+cause(err))
				n = 0
			case !alone:
				break all
			}
		}
	}
	if err := c.forgetLost(limited, now); err != nil && limited.Err() == nil {
		faults = append(faults, "contents without a file: "+cause(err))
	}
	if len(faults) > 0 {
		return fault{text: strings.Join(faults, "; ")}
	}
	return nil
}

func purgeTasks(tx *db.Tx, ctx context.Context, now time.Time) (int64, error) {
	projects, err := tx.ProjectsToPurge(ctx, now)
	if err != nil {
		return 0, err
	}
	tasks, err := tx.TasksToPurge(ctx, gen.TasksToPurgeParams{Now: now, Projects: projects})
	if err != nil || len(tasks) == 0 {
		return 0, err
	}
	return int64(len(tasks)), purge(ctx, tx, tasks, feed.Origin{Via: "system"})
}

// purge deletes tasks for good. Of each stays an entry in the audit log.
func purge(ctx context.Context, tx *db.Tx, tasks []gen.TasksToPurgeRow, by feed.Origin) error {
	ids := make([]uuid.UUID, len(tasks))
	entries := map[uuid.UUID][]feed.Kind{}
	for i, task := range tasks {
		ids[i] = task.ID
		if !task.WithWorkspace { // the audit log goes with the workspace
			entries[task.WorkspaceID] = append(entries[task.WorkspaceID], feed.TaskPurged{Project: task.ProjectID, Task: task.ID, Key: task.Key})
		}
	}
	// The files stay behind without their task, so that their content is found and deleted later.
	for _, do := range []func(context.Context, []uuid.UUID) error{tx.DetachFiles, tx.DeleteHistoryOfTasks, tx.DeleteTasks} {
		if err := do(ctx, ids); err != nil {
			return err
		}
	}
	for workspace, events := range entries {
		by.Workspace = workspace
		if err := feed.Add(ctx, tx, by, events...); err != nil {
			return err
		}
	}
	return nil
}

func purgeProjects(tx *db.Tx, ctx context.Context, now time.Time) (int64, error) {
	projects, err := tx.ProjectsToPurge(ctx, now)
	if err != nil {
		return 0, err
	}
	if n, err := tx.DeleteHistoryOfProjects(ctx, projects); err != nil || n > 0 {
		return n, err
	}
	return tx.DeleteProjects(ctx, projects)
}

// purgeWorkspaces empties the tables that can be large in batches and deletes the rest at once.
func purgeWorkspaces(tx *db.Tx, ctx context.Context, now time.Time) (int64, error) {
	workspaces, err := tx.WorkspacesToPurge(ctx, now)
	if err != nil {
		return 0, err
	}
	for _, batch := range []func(context.Context, []uuid.UUID) (int64, error){
		tx.DeleteHistoryOfWorkspaces, tx.DeleteNotificationsOfWorkspaces, tx.DeleteDeliveriesOfWorkspaces, tx.DeleteImportItemsOfWorkspaces, tx.DeleteWorkspaces,
	} {
		if n, err := batch(ctx, workspaces); err != nil || n > 0 {
			return n, err
		}
	}
	return 0, nil
}

// forgetFiles deletes first the content and then the row. If it is interrupted, the next night finds the row again.
func (c *cleaner) forgetFiles(tx *db.Tx, ctx context.Context, now time.Time) (int64, error) {
	old, err := tx.FilesToForget(ctx, now)
	if err != nil || len(old) == 0 {
		return 0, err
	}
	ids := make([]uuid.UUID, len(old))
	for i, file := range old {
		ids[i] = file.ID
		for _, key := range []string{file.StorageKey, files.ThumbnailKey(file.StorageKey)} {
			if err := c.contents.Delete(ctx, key); err != nil {
				return 0, err
			}
		}
	}
	return int64(len(old)), tx.ForgetFiles(ctx, ids)
}

// forgetExports deletes first the content and then the row, like forgetFiles.
func (c *cleaner) forgetExports(tx *db.Tx, ctx context.Context, now time.Time) (int64, error) {
	old, err := tx.ExportsToForget(ctx, now)
	if err != nil || len(old) == 0 {
		return 0, err
	}
	ids := make([]uuid.UUID, len(old))
	for i, export := range old {
		ids[i] = export.ID
		if export.StorageKey == "" {
			continue
		}
		if err := c.contents.Delete(ctx, export.StorageKey); err != nil {
			return 0, err
		}
	}
	return int64(len(old)), tx.ForgetExports(ctx, ids)
}

const keepIncoming = 24 * time.Hour // uploads that never ended

// forgetLost deletes uploads that never ended, and the contents that no file and no person has had for seven days. Such are
// left by a crash, a new picture of a person or a restore. A backup may still name them, and somebody may go back to the
// database from before the restore.
func (c *cleaner) forgetLost(ctx context.Context, now time.Time) error {
	if err := c.contents.Clean(now.Add(-keepIncoming)); err != nil {
		return err
	}
	var some []string
	forget := func() error {
		originals := make([]string, len(some))
		for i, key := range some {
			originals[i] = files.Original(key)
		}
		var old []string
		if err := c.database.Work(ctx, func(tx *db.Tx) error {
			used, err := tx.KeysInUse(ctx, originals)
			if err != nil {
				return err
			}
			lost := slices.DeleteFunc(some, func(key string) bool { return slices.Contains(used, files.Original(key)) })
			old, err = tx.ForgetLost(ctx, gen.ForgetLostParams{Keys: lost, Now: now})
			return err
		}); err != nil {
			return err
		}
		for _, key := range old {
			if err := c.contents.Delete(ctx, key); err != nil {
				return err
			}
		}
		some = some[:0]
		return nil
	}
	if err := c.contents.List(ctx, func(content storage.Info) error {
		// A newer one may get its owner at this moment.
		if !content.At.Before(now.Add(-keepIncoming)) {
			return nil
		}
		if some = append(some, content.Key); len(some) < 500 {
			return nil
		}
		return forget()
	}); err != nil {
		return err
	}
	return forget()
}
