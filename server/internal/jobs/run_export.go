package jobs

import (
	"context"
	"errors"
	"time"

	"github.com/riverqueue/river"

	"github.com/KevinPanchal2444/taskpro/server/internal/exports"
)

const (
	exportTime  = 24 * time.Hour
	exportTries = 3
)

// exporter writes exports. Each try begins anew.
type exporter struct {
	river.WorkerDefaults[exports.Run]
	exports *exports.Service
}

func (*exporter) Timeout(*river.Job[exports.Run]) time.Duration { return exportTime }

func (w *exporter) Work(ctx context.Context, job *river.Job[exports.Run]) error {
	err := w.exports.Work(ctx, job.Args.Export)
	isLate := errors.Is(ctx.Err(), context.DeadlineExceeded)
	switch {
	case errors.Is(err, exports.ErrOver):
		return notNeeded("it has ended, or another try has begun")
	case err == nil || !isLate && (ctx.Err() != nil || job.Attempt < exportTries):
		return err
	}
	late, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Minute)
	defer cancel()
	if err := w.exports.Fail(late, job.Args.Export, map[bool]string{true: "too_long", false: "internal"}[isLate]); err != nil && !errors.Is(err, exports.ErrOver) {
		return err
	}
	return fault{cause(err), true}
}
