package jobs

import (
	"context"
	"time"

	"github.com/riverqueue/river"

	"github.com/KevinPanchal2444/taskpro/server/internal/db"
	"github.com/KevinPanchal2444/taskpro/server/internal/db/gen"
	"github.com/KevinPanchal2444/taskpro/server/internal/mail"
)

// warnAgain is how long a trouble that stays is not mailed again. It must be shorter than keepEnded, because the queue is
// what remembers the last mail.
const warnAgain = 3 * 24 * time.Hour

type watchServer struct{}

func (watchServer) Kind() string { return "watch_server" }

// watchman mails the administrators of the installation what they must not learn too late.
type watchman struct {
	river.WorkerDefaults[watchServer]
	database *db.DB
	troubles func(context.Context) ([]mail.Kind, error) // what is wrong now
	now      func() time.Time
}

func (w *watchman) Work(ctx context.Context, _ *river.Job[watchServer]) error {
	troubles, err := w.troubles(ctx)
	if err != nil || len(troubles) == 0 {
		return err
	}
	return w.database.Work(ctx, func(tx *db.Tx) error {
		for _, trouble := range troubles {
			admins, err := tx.AdminsToWarn(ctx, gen.AdminsToWarnParams{Mail: string(trouble), Since: w.now().Add(-warnAgain)})
			if err != nil {
				return err
			}
			for _, admin := range admins {
				if err := tx.Queue(ctx, mail.Job{Mail: trouble, ID: admin}); err != nil {
					return err
				}
			}
		}
		return nil
	})
}
