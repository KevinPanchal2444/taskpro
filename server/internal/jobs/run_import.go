package jobs

import (
	"context"
	"errors"
	"time"

	"github.com/riverqueue/river"

	"github.com/KevinPanchal2444/taskpro/server/internal/imports"
)

const (
	importTime  = 24 * time.Hour
	importTries = 5 // with pauses of 1, 2, 4 and 8 minutes in between
)

// importer runs imports and trial runs. Each try goes on where the last one stopped.
type importer struct {
	river.WorkerDefaults[imports.Run]
	imports *imports.Service
}

func (*importer) Timeout(*river.Job[imports.Run]) time.Duration { return importTime }

func (w *importer) Work(ctx context.Context, job *river.Job[imports.Run]) error {
	err := w.imports.Work(ctx, job.Args.Import)
	switch {
	case errors.Is(err, imports.ErrOver):
		return notNeeded("it was cancelled, or another run has ended it")
	case err == nil || ctx.Err() != nil || job.Attempt < importTries:
		return err
	}
	if err := w.imports.Fail(ctx, job.Args.Import); err != nil && !errors.Is(err, imports.ErrOver) {
		return err
	}
	return fault{cause(err), true}
}

type resumeImports struct{}

func (resumeImports) Kind() string { return "resume_imports" }

// resumer looks for imports whose server was killed. Their jobs count as running for a day, so new ones take over.
type resumer struct {
	river.WorkerDefaults[resumeImports]
	imports *imports.Service
}

func (w *resumer) Work(ctx context.Context, _ *river.Job[resumeImports]) error {
	return w.imports.Resume(ctx)
}
