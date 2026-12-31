package workspaces

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/google/uuid"

	"github.com/KevinPanchal2444/taskpro/server/internal/access"
	"github.com/KevinPanchal2444/taskpro/server/internal/db"
	"github.com/KevinPanchal2444/taskpro/server/internal/db/gen"
	"github.com/KevinPanchal2444/taskpro/server/internal/feed"
	"github.com/KevinPanchal2444/taskpro/server/internal/identity"
)

const mostTypes = 30 // of a workspace, without the archived ones

// ErrTypeTaken means a name, whatever its capital letters.
var ErrTypeTaken = errors.New("another type has this name")

func typeDone(rows int64, err error) error {
	if _, constraint := db.Refused(err); constraint == "task_types_name" {
		return ErrTypeTaken
	}
	return done(rows, err)
}

// checkType looks at a type as it becomes, and at how many there are beside it.
func checkType(name *string, others int) error {
	var faults identity.Invalid
	*name = strings.TrimSpace(*name)
	faults.CheckName("name", *name, 40)
	if others >= mostTypes {
		faults.Refuse("name", "too_many", fmt.Sprintf("A workspace can have %d types. Archive one first", mostTypes))
	}
	if faults != nil {
		return faults
	}
	return nil
}

func inUse(t gen.TaskTypesRow) bool { return t.ArchivedAt == nil }

// AddType puts a new type of tasks behind the others.
func AddType(ctx context.Context, tx *db.Tx, by Actor, name, icon, color string) (t gen.TaskTypesRow, err error) {
	if err := lock(ctx, tx, access.TypesManage); err != nil {
		return t, err
	}
	all, err := tx.TaskTypes(ctx)
	if err != nil {
		return t, err
	}
	t = gen.TaskTypesRow{Name: name, Icon: icon, Color: color, Position: 1}
	others := 0
	for _, other := range all {
		t.Position = max(t.Position, other.Position+1)
		if inUse(other) {
			others++
		}
	}
	if err := checkType(&t.Name, others); err != nil {
		return t, err
	}
	if t.ID, err = tx.AddType(ctx, gen.AddTypeParams{Name: t.Name, Icon: icon, Color: color, Position: t.Position}); err != nil {
		return t, typeDone(0, err)
	}
	return t, feed.Add(ctx, tx, by.Origin, feed.TypeChanged{Type: t.ID})
}

// TypeChange leaves unchanged what is nil.
type TypeChange struct {
	Name, Icon, Color *string
	Place             *int32 // among those that are not archived, from 1 on
	Default, Archived *bool
}

// ChangeType changes a type of tasks. Exactly one is the default, so that one can only be replaced, not archived.
func ChangeType(ctx context.Context, tx *db.Tx, by Actor, id uuid.UUID, c TypeChange) error {
	if err := lock(ctx, tx, access.TypesManage); err != nil {
		return err
	}
	all, err := tx.TaskTypes(ctx)
	if err != nil {
		return err
	}
	at := slices.IndexFunc(all, func(t gen.TaskTypesRow) bool { return t.ID == id })
	if at < 0 {
		return access.ErrHidden
	}
	was := all[at]
	name, icon, color, archived := was.Name, was.Icon, was.Color, !inUse(was)
	for _, part := range []struct{ to, from *string }{{&name, c.Name}, {&icon, c.Icon}, {&color, c.Color}} {
		if part.from != nil {
			*part.to = *part.from
		}
	}
	if c.Archived != nil {
		archived = *c.Archived
	}
	becomesDefault := c.Default != nil && *c.Default && !was.IsDefault
	switch {
	case c.Default != nil && !*c.Default && was.IsDefault:
		return identity.Invalid{{Field: "is_default", Code: "needed", Message: "Make another type the default instead"}}
	case archived && (was.IsDefault || becomesDefault):
		return identity.Invalid{{Field: "archived", Code: "is_default", Message: "New tasks get this type. Make another one the default first"}}
	}
	others := 0
	for _, other := range all {
		if inUse(other) && !inUse(was) && !archived { // only one that comes back makes them more
			others++
		}
	}
	if err := checkType(&name, others); err != nil {
		return err
	}

	order := place(all, was, archived, c.Place)
	isMoved := !slices.EqualFunc(order, all, func(id uuid.UUID, t gen.TaskTypesRow) bool { return id == t.ID })
	isOther := name != was.Name || icon != was.Icon || color != was.Color || archived == inUse(was)
	if !isMoved && !isOther && !becomesDefault {
		return feed.ErrUnchanged
	}
	if isOther {
		if err := typeDone(tx.ChangeType(ctx, gen.ChangeTypeParams{ID: id, Name: name, Icon: icon, Color: color, Archived: archived})); err != nil {
			return err
		}
	}
	if becomesDefault {
		if err := errors.Join(tx.ClearDefaultType(ctx), tx.SetDefaultType(ctx, id)); err != nil {
			return done(1, err)
		}
	}
	if isMoved {
		if err := tx.PlaceTypes(ctx, order); err != nil {
			return done(1, err)
		}
	}
	return feed.Add(ctx, tx, by.Origin, feed.TypeChanged{Type: id})
}

// place gives the new order. Without a place nothing moves.
func place(all []gen.TaskTypesRow, t gen.TaskTypesRow, archived bool, place *int32) []uuid.UUID {
	var used, away, same []uuid.UUID
	for _, other := range all {
		same = append(same, other.ID)
		switch {
		case other.ID == t.ID:
		case inUse(other):
			used = append(used, other.ID)
		default:
			away = append(away, other.ID)
		}
	}
	if place == nil || archived {
		return same
	}
	at := min(int(*place)-1, len(used))
	return slices.Concat(used[:at], []uuid.UUID{t.ID}, used[at:], away)
}
