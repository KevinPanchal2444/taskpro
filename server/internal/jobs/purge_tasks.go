package jobs

import (
	"context"

	"github.com/riverqueue/river"

	"github.com/KevinPanchal2444/taskpro/server/internal/db"
	"github.com/KevinPanchal2444/taskpro/server/internal/db/gen"
	"github.com/KevinPanchal2444/taskpro/server/internal/feed"
	"github.com/KevinPanchal2444/taskpro/server/internal/tasks"
)

// purger deletes one task for good because somebody has asked for it. The nightly cleaning does the same after 30 days.
type purger struct {
	river.WorkerDefaults[tasks.Purge]
	database *db.DB
}

func (p *purger) Work(ctx context.Context, job *river.Job[tasks.Purge]) error {
	for some, any := true, false; some; any = true {
		if err := p.database.Work(ctx, func(tx *db.Tx) error {
			rows, err := tx.TasksToPurgeNow(ctx, job.Args.Task)
			if some = len(rows) > 0; err != nil || !some {
				return err
			}
			if err := tx.ActAs(ctx, gen.ActAsParams{UserID: job.Args.Person, WorkspaceID: job.Args.Workspace}); err != nil {
				return err
			}
			batch := make([]gen.TasksToPurgeRow, len(rows))
			for i, r := range rows {
				batch[i] = gen.TasksToPurgeRow(r)
			}
			return purge(ctx, tx, batch, feed.Origin{Via: job.Args.Via})
		}); err != nil {
			return err
		}
		if !some && !any {
			return notNeeded("it is no longer in the bin")
		}
	}
	return nil
}
