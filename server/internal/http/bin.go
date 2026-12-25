package http

import (
	"cmp"
	"context"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/KevinPanchal2444/taskpro/server/internal/db"
	"github.com/KevinPanchal2444/taskpro/server/internal/db/gen"
	"github.com/KevinPanchal2444/taskpro/server/internal/feed"
	"github.com/KevinPanchal2444/taskpro/server/internal/tasks"
)

type deletedTasks struct {
	Body struct {
		Count int `json:"count" doc:"The task and everything below it. 0: it was in the bin already"`
	}
}

func (s *Server) deleteTask(ctx context.Context, tx *db.Tx, in *struct {
	ID uuid.UUID `path:"id"`
}) (*deletedTasks, error) {
	events, err := tasks.Delete(ctx, tx, in.ID)
	var out deletedTasks
	if out.Body.Count = len(events); err != nil {
		return &out, err
	}
	return &out, feed.Add(ctx, tx, s.sentFrom(ctx), events...)
}

func (s *Server) restoreTask(ctx context.Context, tx *db.Tx, in *struct {
	ID uuid.UUID `path:"id"`
}) (*task, error) {
	events, err := tasks.Restore(ctx, tx, in.ID)
	if err != nil && !errors.Is(err, feed.ErrUnchanged) {
		return nil, err
	}
	if err != nil {
		out, wrong := showTask(ctx, tx, in.ID)
		return out, cmp.Or(wrong, err)
	}
	return s.showChanged(ctx, tx, in.ID, events...)
}

type binItem struct {
	taskItem
	DeletedBy *uuid.UUID `json:"deleted_by" nullable:"true"`
}

type binPage struct {
	Body list[binItem]
}

func bin(ctx context.Context, tx *db.Tx, in *struct {
	ID     uuid.UUID `path:"id"`
	Limit  int32     `query:"limit" minimum:"1" maximum:"200" default:"50"`
	Cursor string    `query:"cursor" doc:"next_cursor of the page before"`
}) (*binPage, error) {
	page := gen.BinOfParams{Project: in.ID, Most: in.Limit}
	if in.Cursor != "" {
		moment, id, _ := strings.Cut(in.Cursor, "~")
		at, wrong := time.Parse(time.RFC3339Nano, moment)
		after, err := uuid.Parse(id)
		if wrong != nil || err != nil {
			return nil, Fault{Code: ValidationFailed, Fields: []FieldFault{{"cursor", "invalid", "This is not a cursor from this list"}}}
		}
		page.Moment, page.After = &at, after
	}
	rows, err := tx.BinOf(ctx, page)
	if err != nil {
		return nil, err
	}
	ids := make([]uuid.UUID, len(rows))
	for i, r := range rows {
		ids[i] = r.ID
	}
	items, err := taskItems(ctx, tx, ids)
	if err != nil {
		return nil, err
	}
	var out binPage
	for i, item := range items { // as many as rows, because both see one moment
		out.Body.Items = append(out.Body.Items, binItem{item, rows[i].DeletedBy})
	}
	if n := len(rows); n == int(in.Limit) {
		next := rows[n-1].DeletedAt.UTC().Format(time.RFC3339Nano) + "~" + rows[n-1].ID.String() // perhaps the next page is empty
		out.Body.NextCursor = &next
	}
	out.Body.Seq, err = tx.NewestNumber(ctx)
	return &out, err
}
