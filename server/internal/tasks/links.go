package tasks

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"

	"github.com/KevinPanchal2444/taskpro/server/internal/access"
	"github.com/KevinPanchal2444/taskpro/server/internal/db"
	"github.com/KevinPanchal2444/taskpro/server/internal/db/gen"
	"github.com/KevinPanchal2444/taskpro/server/internal/feed"
	"github.com/KevinPanchal2444/taskpro/server/internal/identity"
)

// mostLinks is for a task, as far as the person sees them. Counting the others would reveal them.
const mostLinks = 100

// ErrLinked means that two tasks have a link of this kind already, whichever way it points.
var ErrLinked = errors.New("these tasks are linked like this already")

// turned names a kind of link as the other task sees it. A link that relates looks the same from both.
var turned = map[string]string{"blocks": "blocked_by", "blocked_by": "blocks", "duplicates": "duplicated_by", "duplicated_by": "duplicates", "relates": "relates"}

// SeenFrom gives the kind of a stored link as one of its tasks sees it.
func SeenFrom(task, from uuid.UUID, kind string) string {
	if task == from {
		return kind
	}
	return turned[kind]
}

// mayLink asks for the right to change one of the two tasks. The database shows and takes a link only from those who see both.
func mayLink(ctx context.Context, tx *db.Tx, one, other uuid.UUID) error {
	if err := tx.May(ctx, access.TasksEdit, one); !errors.Is(err, access.ErrForbidden) {
		return err
	}
	return tx.May(ctx, access.TasksEdit, other)
}

// Link links a task with another one. kind is how the task sees it.
func Link(ctx context.Context, tx *db.Tx, id, other uuid.UUID, kind string) ([]feed.Kind, error) {
	if id == other {
		return nil, identity.Invalid{{Field: "task_id", Code: "self", Message: "A task cannot be linked to itself"}}
	}
	ends, err := tx.LinkEnds(ctx, []uuid.UUID{id, other})
	if err != nil {
		return nil, err
	}
	at := map[uuid.UUID]gen.LinkEndsRow{}
	for _, e := range ends {
		at[e.ID] = e
	}
	task, ok := at[id]
	if !ok {
		return nil, access.ErrHidden // it is in the bin
	}
	to, ok := at[other]
	if !ok {
		return nil, identity.Invalid{{Field: "task_id", Code: "unknown", Message: "This task does not exist, or you cannot see it"}}
	}
	if err := mayLink(ctx, tx, task.ProjectID, to.ProjectID); err != nil {
		return nil, err
	}
	for _, end := range []uuid.UUID{id, other} {
		if all, err := tx.LinksOf(ctx, end); err != nil {
			return nil, err
		} else if len(all) >= mostLinks {
			return nil, identity.Invalid{{Field: "task_id", Code: "too_many", Message: fmt.Sprintf("A task can have %d links. Remove one first", mostLinks)}}
		}
	}
	from, stored := task, kind
	if kind == "blocked_by" || kind == "duplicated_by" {
		from, to, stored = to, task, turned[kind]
	}
	link, err := tx.AddLink(ctx, gen.AddLinkParams{FromProject: from.ProjectID, FromTask: from.ID, ToProject: to.ProjectID, ToTask: to.ID, Kind: stored})
	if _, constraint := db.Refused(err); constraint == "task_links_once" {
		return nil, ErrLinked
	} else if err != nil {
		return nil, done(err)
	}
	return []feed.Kind{
		feed.TaskLinked{Project: from.ProjectID, Task: from.ID, Link: link, Kind: stored, Other: to.ID, OtherKey: to.Key},
		feed.TaskLinked{Project: to.ProjectID, Task: to.ID, Link: link, Kind: turned[stored], Other: from.ID, OtherKey: from.Key},
	}, nil
}

// Unlink removes a link from both tasks.
func Unlink(ctx context.Context, tx *db.Tx, link uuid.UUID) ([]feed.Kind, error) {
	l, err := tx.LinkToRemove(ctx, link)
	if err != nil {
		return nil, db.Found(err)
	}
	if err := mayLink(ctx, tx, l.FromProjectID, l.ToProjectID); err != nil {
		return nil, err
	}
	if n, err := tx.RemoveLink(ctx, link); err != nil {
		return nil, done(err)
	} else if n == 0 {
		return nil, access.ErrForbidden // or somebody else has just removed it
	}
	return []feed.Kind{
		feed.TaskUnlinked{Project: l.FromProjectID, Task: l.FromTaskID, Link: link, Kind: l.Kind, Other: l.ToTaskID, OtherKey: l.ToKey},
		feed.TaskUnlinked{Project: l.ToProjectID, Task: l.ToTaskID, Link: link, Kind: turned[l.Kind], Other: l.FromTaskID, OtherKey: l.FromKey},
	}, nil
}
