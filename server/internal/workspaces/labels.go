package workspaces

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"

	"github.com/KevinPanchal2444/taskpro/server/internal/access"
	"github.com/KevinPanchal2444/taskpro/server/internal/db"
	"github.com/KevinPanchal2444/taskpro/server/internal/db/gen"
	"github.com/KevinPanchal2444/taskpro/server/internal/feed"
	"github.com/KevinPanchal2444/taskpro/server/internal/identity"
)

const mostLabels = 500

// ErrLabelTaken means a name, whatever its capital letters.
var ErrLabelTaken = errors.New("another label has this name")

func labelDone(rows int64, err error) error {
	if _, constraint := db.Refused(err); constraint == "labels_name" {
		return ErrLabelTaken
	}
	return done(rows, err)
}

func checkLabelName(name *string) error {
	var faults identity.Invalid
	*name = strings.TrimSpace(*name)
	faults.CheckName("name", *name, 40)
	if faults != nil {
		return faults
	}
	return nil
}

// AddLabel makes a label for all projects of the workspace.
func AddLabel(ctx context.Context, tx *db.Tx, by Actor, name, color string) (gen.LabelsRow, error) {
	l := gen.LabelsRow{Name: name, Color: color}
	if err := checkLabelName(&l.Name); err != nil {
		return l, err
	}
	if err := lock(ctx, tx, access.LabelsCreate); err != nil {
		return l, err
	}
	all, err := tx.Labels(ctx)
	if err != nil {
		return l, err
	}
	if len(all) >= mostLabels {
		return l, identity.Invalid{{Field: "name", Code: "too_many", Message: fmt.Sprintf("A workspace can have %d labels. Delete one first", mostLabels)}}
	}
	if l.ID, err = tx.AddLabel(ctx, gen.AddLabelParams{Name: l.Name, Color: color}); err != nil {
		return l, labelDone(0, err)
	}
	return l, feed.Add(ctx, tx, by.Origin, feed.LabelCreated{Label: l.ID})
}

// ChangeLabel leaves unchanged what is nil.
func ChangeLabel(ctx context.Context, tx *db.Tx, by Actor, label uuid.UUID, name, color *string) error {
	if name != nil {
		if err := checkLabelName(name); err != nil {
			return err
		}
	}
	if err := lock(ctx, tx, access.LabelsManage); err != nil {
		return err
	}
	was, err := tx.LabelToChange(ctx, label)
	if err != nil {
		return db.Found(err)
	}
	if differs(was.Name, name) == nil && differs(was.Color, color) == nil {
		return feed.ErrUnchanged
	}
	if err := labelDone(tx.ChangeLabel(ctx, gen.ChangeLabelParams{ID: label, Name: name, Color: color})); err != nil {
		return err
	}
	return feed.Add(ctx, tx, by.Origin, feed.LabelUpdated{Label: label})
}

// DeleteLabel deletes a label, which takes it off all tasks.
func DeleteLabel(ctx context.Context, tx *db.Tx, by Actor, label uuid.UUID) error {
	if err := lock(ctx, tx, access.LabelsManage); err != nil {
		return err
	}
	if n, err := tx.DeleteLabel(ctx, label); err != nil {
		return done(0, err)
	} else if n == 0 {
		return access.ErrHidden
	}
	return feed.Add(ctx, tx, by.Origin, feed.LabelDeleted{Label: label})
}
