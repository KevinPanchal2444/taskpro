package db

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/KevinPanchal2444/taskpro/server/internal/access"
	"github.com/KevinPanchal2444/taskpro/server/internal/db/gen"
)

// May asks the database whether the person of this transaction has the permission. It answers nil, access.ErrHidden or
// access.ErrForbidden, or another error if it cannot tell. The project counts only for permissions in a project.
//
// In an archived project it says no to project.manage, because it cannot know what for: the database refuses new statuses
// and names there, but lets project.manage take the project out of the archive.
func (tx *Tx) May(ctx context.Context, permission access.Permission, project uuid.UUID) error {
	var answer string
	var err error
	switch permission.Scope() {
	case "workspace":
		answer, err = tx.AskWorkspace(ctx, string(permission))
	case "project":
		answer, err = tx.AskProject(ctx, gen.AskProjectParams{Project: project, Permission: string(permission)})
	default:
		return fmt.Errorf("no role contains the permission %q, so the database cannot be asked for it", permission)
	}
	switch {
	case err != nil:
		return err
	case answer == "allowed":
		return nil
	case answer == "visible":
		return access.ErrForbidden
	}
	return access.ErrHidden
}

// Found turns "no row" into the answer for what does not exist, or what the person may not see.
func Found(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return access.ErrHidden
	}
	return err
}
