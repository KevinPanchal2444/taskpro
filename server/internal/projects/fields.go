package projects

import (
	"context"
	"fmt"
	"slices"

	"github.com/google/uuid"

	"github.com/KevinPanchal2444/taskpro/server/internal/access"
	"github.com/KevinPanchal2444/taskpro/server/internal/db"
	"github.com/KevinPanchal2444/taskpro/server/internal/db/gen"
	"github.com/KevinPanchal2444/taskpro/server/internal/feed"
	"github.com/KevinPanchal2444/taskpro/server/internal/identity"
	"github.com/KevinPanchal2444/taskpro/server/internal/workspaces"
)

// MostFields is for a project. It keeps a task small and its form usable.
const MostFields = 30

// UseField shows an extra field of the workspace in a project, or changes its place there.
func UseField(ctx context.Context, tx *db.Tx, by workspaces.Actor, project, field uuid.UUID, position int32, required bool) error {
	if err := lock(ctx, tx, access.ProjectManage, project); err != nil {
		return err
	}
	used, err := tx.FieldsOf(ctx, project)
	if err != nil {
		return err
	}
	i := slices.IndexFunc(used, func(f gen.FieldsOfRow) bool { return f.ID == field })
	if i >= 0 && used[i].Position == position && used[i].Required == required {
		return feed.ErrUnchanged
	}
	if i < 0 {
		if len(used) >= MostFields {
			return identity.Invalid{{Field: "field_id", Code: "too_many", Message: fmt.Sprintf("A project can use %d fields. Remove one first", MostFields)}}
		}
		if ok, err := tx.IsField(ctx, field); err != nil {
			return err
		} else if !ok {
			return access.ErrHidden
		}
	}
	if err := tx.UseField(ctx, gen.UseFieldParams{Project: project, Field: field, Position: position, Required: required}); err != nil {
		return done(1, err)
	}
	return feed.Add(ctx, tx, by.Origin, feed.FieldChanged{Field: field})
}

// DropField hides an extra field in a project. The values stay stored and come back with it.
func DropField(ctx context.Context, tx *db.Tx, by workspaces.Actor, project, field uuid.UUID) error {
	if err := lock(ctx, tx, access.ProjectManage, project); err != nil {
		return err
	}
	if n, err := tx.DropField(ctx, gen.DropFieldParams{Project: project, Field: field}); err != nil {
		return done(0, err)
	} else if n == 0 {
		return access.ErrHidden
	}
	return feed.Add(ctx, tx, by.Origin, feed.FieldChanged{Field: field})
}
