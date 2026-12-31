package workspaces

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"

	"github.com/KevinPanchal2444/taskpro/server/internal/access"
	"github.com/KevinPanchal2444/taskpro/server/internal/db"
	"github.com/KevinPanchal2444/taskpro/server/internal/db/gen"
	"github.com/KevinPanchal2444/taskpro/server/internal/feed"
	"github.com/KevinPanchal2444/taskpro/server/internal/filter"
	"github.com/KevinPanchal2444/taskpro/server/internal/identity"
)

const (
	mostViews    = 100    // of one person
	longestQuery = 20_000 // bytes
)

// ViewQuery is what a view shows, as it is stored. The filter is whole: it also names the project.
type ViewQuery struct {
	Filter   []filter.Condition `json:"filter" maxItems:"20" doc:"As for /tasks/query. It is stored as it is: me and today mean the person who looks and the day on which they look. It can name things that others cannot see or that were deleted since; these match nothing"`
	Sort     []filter.Sort      `json:"sort" maxItems:"3"`
	Columns  []string           `json:"columns" maxItems:"41" uniqueItems:"true" pattern:"^(key|title|status|priority|assignee|labels|type|(start|due)_date|(created|updated)_at|custom:[0-9a-f-]{36})$" doc:"Of the list: key, title, status, priority, assignee, labels, type, start_date, due_date, created_at, updated_at, or custom: and the id of an extra field. Empty: the usual ones"`
	Finished bool               `json:"finished,omitempty" doc:"On a board: also what was finished long ago"`
}

// View is what somebody saves. Its project never changes.
type View struct {
	Project *uuid.UUID
	Name    string
	Layout  string
	Shared  bool
	Query   ViewQuery
}

// check refuses what could not be shown, and gives the query as it is stored.
func (v *View) check(ctx context.Context, tx *db.Tx) ([]byte, error) {
	var faults identity.Invalid
	v.Name = strings.TrimSpace(v.Name)
	faults.CheckName("name", v.Name, 80)
	if v.Layout == "board" && v.Project == nil {
		faults.Refuse("layout", "needs_project", "A board shows one project")
	}
	if faults != nil {
		return nil, faults
	}
	if err := filter.Check(ctx, tx, v.Query.Filter, v.Query.Sort, v.Project); err != nil {
		return nil, err
	}
	query, err := json.Marshal(v.Query)
	if err == nil && len(query) > longestQuery {
		err = identity.Invalid{{Field: "query", Code: "too_long", Message: "The filter has too many values"}}
	}
	if err == nil && v.Shared && v.Project == nil { // guests know only the people of their projects
		err = tx.May(ctx, access.MembersRead, uuid.Nil)
	}
	return query, err
}

// AddView saves a view for the person.
func AddView(ctx context.Context, tx *db.Tx, by Actor, v View) (uuid.UUID, error) {
	if err := lock(ctx, tx, access.ViewsOwn); err != nil {
		return uuid.Nil, err
	}
	query, err := v.check(ctx, tx)
	if err != nil {
		return uuid.Nil, err
	}
	n, err := tx.CountOwnViews(ctx)
	if err != nil {
		return uuid.Nil, err
	}
	if n >= mostViews {
		return uuid.Nil, identity.Invalid{{Field: "name", Code: "too_many", Message: fmt.Sprintf("You can have %d views. Delete one first", mostViews)}}
	}
	id, err := tx.AddView(ctx, gen.AddViewParams{Project: v.Project, Name: v.Name, Layout: v.Layout, Query: query, Shared: v.Shared})
	if err != nil {
		return uuid.Nil, done(0, err)
	}
	return id, feed.Add(ctx, tx, by.Origin, feed.ViewChanged{View: id, Owner: by.User, Project: v.Project, Shared: v.Shared})
}

// ChangeView lets change work on a view of the person.
func ChangeView(ctx context.Context, tx *db.Tx, by Actor, id uuid.UUID, change func(*View)) error {
	if err := lock(ctx, tx, access.ViewsOwn); err != nil {
		return err
	}
	was, err := tx.OwnView(ctx, id)
	if err != nil {
		return db.Found(err)
	}
	v := View{Project: was.ProjectID, Name: was.Name, Layout: was.Layout, Shared: was.Shared}
	if err := json.Unmarshal(was.Query, &v.Query); err != nil {
		return err
	}
	before, err := json.Marshal(v.Query)
	if err != nil {
		return err
	}
	change(&v)
	query, err := v.check(ctx, tx)
	if err != nil {
		return err
	}
	if v.Name == was.Name && v.Layout == was.Layout && v.Shared == was.Shared && bytes.Equal(query, before) {
		return feed.ErrUnchanged
	}
	if err := done(tx.ChangeView(ctx, gen.ChangeViewParams{ID: id, Name: v.Name, Layout: v.Layout, Query: query, Shared: v.Shared})); err != nil {
		return err
	}
	// Those from whom it was taken away must hear of it too.
	return feed.Add(ctx, tx, by.Origin, feed.ViewChanged{View: id, Owner: by.User, Project: v.Project, Shared: v.Shared || was.Shared})
}

// DeleteView deletes a view of the person.
func DeleteView(ctx context.Context, tx *db.Tx, by Actor, id uuid.UUID) error {
	if err := lock(ctx, tx, access.ViewsOwn); err != nil {
		return err
	}
	was, err := tx.OwnView(ctx, id)
	if err != nil {
		return db.Found(err)
	}
	if err := done(tx.DeleteView(ctx, id)); err != nil {
		return err
	}
	shared := was.Shared
	if shared && was.ProjectID != nil {
		// Nobody writes events for a project that they cannot see any more. The others then lose the view when they load next.
		switch err := tx.May(ctx, access.ProjectRead, *was.ProjectID); {
		case errors.Is(err, access.ErrHidden):
			shared = false
		case err != nil:
			return err
		}
	}
	return feed.Add(ctx, tx, by.Origin, feed.ViewChanged{View: id, Owner: by.User, Project: was.ProjectID, Shared: shared})
}
