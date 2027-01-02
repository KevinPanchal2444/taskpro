// Package exports writes what a person may see into a ZIP file: everything as JSON, the tasks as a table, and the files.
// docs/admin/en/export.md describes the format, and the package imports reads it. The copy of one's own data is in personal.go.
package exports

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/KevinPanchal2444/taskpro/server/internal/access"
	"github.com/KevinPanchal2444/taskpro/server/internal/db"
	"github.com/KevinPanchal2444/taskpro/server/internal/db/gen"
	"github.com/KevinPanchal2444/taskpro/server/internal/feed"
	"github.com/KevinPanchal2444/taskpro/server/internal/identity"
	"github.com/KevinPanchal2444/taskpro/server/internal/storage"
)

// Service writes the exports of all workspaces.
type Service struct {
	DB      *db.DB
	Files   storage.Store
	HasRoom func(int64) bool // nil: nobody knows
	Log     *slog.Logger
	Pause   time.Duration // between two parts, for everybody else
}

// Run is the job that writes one export.
type Run struct {
	Export uuid.UUID `json:"export"`
}

func (Run) Kind() string  { return "run_export" }
func (Run) Queue() string { return "slow" }
func (Run) Priority() int { return 1 }

// ErrOver means that the export has ended, or that another try has begun.
var ErrOver = errors.New("the export is over")

// failure ends an export: another try would not help.
type failure string

func (f failure) Error() string { return "the export cannot go on: " + string(f) }

// may asks for the right that an export of this kind needs. It is asked again for every part of it.
func may(ctx context.Context, tx *db.Tx, kind string, project *uuid.UUID) error {
	switch {
	case kind == "project" && project != nil:
		return tx.May(ctx, access.ProjectExport, *project)
	case kind == "workspace" && project == nil:
		return tx.May(ctx, access.WorkspaceExport, uuid.Nil)
	case kind == "audit" && project == nil:
		return tx.May(ctx, access.AuditRead, uuid.Nil)
	}
	return identity.Invalid{{Field: "project_id", Code: "invalid", Message: "Name a project for an export of a project, and for no other"}}
}

// Create queues an export.
func Create(ctx context.Context, tx *db.Tx, by feed.Origin, kind string, project *uuid.UUID) error {
	if err := may(ctx, tx, kind, project); err != nil {
		return err
	}
	if underway, err := tx.ExportUnderway(ctx, gen.ExportUnderwayParams{Kind: kind, Project: project}); err != nil {
		return err
	} else if underway {
		return identity.Invalid{{Field: "kind", Code: "underway", Message: "Such an export is being prepared already"}}
	}
	id, err := tx.AddExport(ctx, gen.AddExportParams{Kind: kind, Project: project})
	if err != nil {
		return err
	}
	if err := tx.Queue(ctx, Run{Export: id}); err != nil {
		return err
	}
	return feed.Add(ctx, tx, by, feed.ExportCreated{Export: id, Project: project, What: kind})
}

// run is one try to write an export.
type run struct {
	*Service
	id      uuid.UUID
	tries   int32
	kind    string
	project *uuid.UUID
	who     db.Who
	named   map[uuid.UUID]bool // people, types, labels and fields that the tasks of a project name
}

func (s *Service) start(ctx context.Context, id uuid.UUID) (*run, error) {
	r := &run{Service: s, id: id, named: map[uuid.UUID]bool{}}
	err := s.DB.Work(ctx, func(tx *db.Tx) error {
		row, err := tx.StartExport(ctx, id)
		r.tries, r.kind, r.project, r.who = row.Tries, row.Kind, row.ProjectID, db.Who{User: row.UserID, Workspace: row.WorkspaceID}
		return err
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrOver
	}
	return r, err
}

// Work writes an export. Any error but ErrOver means that it should be tried again.
func (s *Service) Work(ctx context.Context, id uuid.UUID) error {
	r, err := s.start(ctx, id)
	if err != nil {
		return err
	}
	ctx, stop := r.alive(ctx)
	defer stop()
	end := gen.EndExportParams{State: "finished"}
	key, size, err := r.write(ctx)
	if f, ok := errors.AsType[failure](err); ok {
		end.State, end.Problem = "failed", new(string(f))
	} else if err != nil {
		return err
	} else {
		end.StorageKey, end.SizeBytes = &key, &size
	}
	if err := r.end(ctx, end); err != nil {
		if key != "" {
			err = errors.Join(err, s.Files.Delete(context.WithoutCancel(ctx), key))
		}
		return err
	}
	return nil
}

// Fail ends an export that was tried often enough.
func (s *Service) Fail(ctx context.Context, id uuid.UUID, why string) error {
	r, err := s.start(ctx, id)
	if err != nil {
		return err
	}
	return r.end(ctx, gen.EndExportParams{State: "failed", Problem: &why})
}

func (r *run) end(ctx context.Context, end gen.EndExportParams) error {
	end.ID, end.Tries = r.id, r.tries
	var older []string
	err := r.DB.Work(ctx, func(tx *db.Tx) error {
		if n, err := tx.EndExport(ctx, end); err != nil {
			return err
		} else if n == 0 {
			return ErrOver
		}
		if end.State != "finished" {
			return nil
		}
		var err error
		older, err = tx.DropOlderExports(ctx, r.id)
		return err
	})
	if err != nil {
		return err
	}
	for _, key := range older {
		if key == "" {
			continue
		}
		if err := r.Files.Delete(ctx, key); err != nil { // the nightly cleaning finds it, because no row names it any more
			r.Log.WarnContext(ctx, "an older export stays until the cleaning", "error", err)
		}
	}
	return nil
}

// alive tells every minute that somebody is at work, and ends the work if another try has begun.
func (r *run) alive(ctx context.Context) (context.Context, func()) {
	ctx, stop := context.WithCancelCause(ctx)
	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case <-time.After(time.Minute):
			}
			_ = r.DB.Work(ctx, func(tx *db.Tx) error {
				n, err := tx.BeatExport(ctx, gen.BeatExportParams{ID: r.id, Tries: r.tries})
				if err == nil && n == 0 {
					stop(ErrOver)
				}
				return err // the next beat comes soon
			})
		}
	}()
	return ctx, func() { stop(nil) }
}

// Resume queues the exports that have been silent for five minutes, because the server was killed.
func (s *Service) Resume(ctx context.Context) error {
	return s.DB.Work(ctx, func(tx *db.Tx) error {
		stalled, err := tx.StalledExports(ctx)
		if err != nil {
			return err
		}
		for _, e := range stalled {
			if e.State != "running" {
				continue
			}
			if err := tx.Queue(ctx, Run{Export: e.ID}); err != nil {
				return err
			}
		}
		return nil
	})
}
