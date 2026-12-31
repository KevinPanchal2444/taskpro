package http

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/KevinPanchal2444/taskpro/server/internal/access"
	"github.com/KevinPanchal2444/taskpro/server/internal/db"
	"github.com/KevinPanchal2444/taskpro/server/internal/filter"
)

func (s *Server) listEndpoints() {
	const query, board = "/tasks/query", "/tasks/board"
	s.withoutEvent["POST "+inWorkspace+query], s.withoutEvent["POST "+inWorkspace+board] = "it only reads", "it only reads"
	workspaceEndpoint(s, "POST", query, access.WorkspaceRead, s.DB.Read, listTasks)
	endpointAsking(s, "POST", board, "", []access.Permission{access.ProjectRead}, s.DB.Read, place(showBoard), showBoard)
}

func reader(ctx context.Context) (filter.Reader, error) {
	session := answerOf(ctx).session
	zone, err := time.LoadLocation(session.Timezone)
	return filter.Reader{ID: session.UserID, Now: time.Now().In(zone)}, err
}

type taskPage struct {
	Body struct {
		List[TaskItem]
		Count *int `json:"count,omitempty" doc:"Only if asked for. 1001 means: more than 1000"`
	}
}

func listTasks(ctx context.Context, tx *db.Tx, in *struct {
	Body struct {
		Filter []filter.Condition `json:"filter,omitempty" maxItems:"20" doc:"All conditions must hold. Without one for projects, archived projects are left out"`
		Sort   []filter.Sort      `json:"sort,omitempty" maxItems:"3" doc:"Without it: the manual order if the filter names one project, otherwise the latest change first"`
		Limit  int                `json:"limit,omitempty" minimum:"1" maximum:"200" default:"50"`
		Cursor string             `json:"cursor,omitempty" doc:"next_cursor of the page before, with the same filter and sort"`
		Count  bool               `json:"count,omitempty"`
	}
}) (*taskPage, error) {
	who, err := reader(ctx)
	if err != nil {
		return nil, err
	}
	b := in.Body
	page, err := filter.List(ctx, tx, b.Filter, b.Sort, who, b.Limit, b.Cursor)
	if err != nil {
		return nil, err
	}
	var out taskPage
	if out.Body.Items, err = taskItems(ctx, tx, page.IDs); err != nil {
		return nil, err
	}
	if page.Next != "" {
		out.Body.NextCursor = &page.Next
	}
	if b.Count {
		n := len(page.IDs)
		if b.Cursor != "" || page.Next != "" { // otherwise this page has them all
			if n, err = filter.Count(ctx, tx, b.Filter, who); err != nil {
				return nil, err
			}
		}
		out.Body.Count = &n
	}
	out.Body.Seq, err = tx.NewestNumber(ctx)
	return &out, err
}

type boardColumn struct {
	StatusID   uuid.UUID  `json:"status_id"`
	Total      int64      `json:"total" doc:"Of all tasks that match, not only of those here"`
	Items      []TaskItem `json:"items" doc:"The first 50 in the manual order"`
	NextCursor *string    `json:"next_cursor" doc:"For /tasks/query with the same filter, this project and this status. null: these are all"`
}

type boardAnswer struct {
	Body struct {
		Columns []boardColumn `json:"columns" doc:"One for each status, in their order"`
		Seq     int64         `json:"seq" doc:"Number of the newest event"`
	}
}

const cardsPerColumn = 50

func showBoard(ctx context.Context, tx *db.Tx, in *struct {
	Body struct {
		ProjectID uuid.UUID          `json:"project_id"`
		Filter    []filter.Condition `json:"filter,omitempty" maxItems:"18" doc:"Without one for projects, because a board shows one"`
	}
}) (*boardAnswer, error) {
	if err := tx.May(ctx, access.ProjectRead, in.Body.ProjectID); err != nil {
		return nil, err
	}
	who, err := reader(ctx)
	if err != nil {
		return nil, err
	}
	statuses, err := tx.StatusesOf(ctx, in.Body.ProjectID)
	if err != nil {
		return nil, err
	}
	columns, err := filter.Board(ctx, tx, in.Body.ProjectID, in.Body.Filter, who, cardsPerColumn)
	if err != nil {
		return nil, err
	}
	var ids []uuid.UUID
	for _, s := range statuses {
		if c := columns[s.ID]; c != nil {
			ids = append(ids, c.IDs...)
		}
	}
	items, err := taskItems(ctx, tx, ids) // in the order of ids
	if err != nil {
		return nil, err
	}
	var out boardAnswer
	for _, s := range statuses {
		column := boardColumn{StatusID: s.ID, Items: []TaskItem{}}
		if c := columns[s.ID]; c != nil {
			column.Total, column.Items, items = c.Total, items[:len(c.IDs)], items[len(c.IDs):]
			if c.Next != "" {
				column.NextCursor = &c.Next
			}
		}
		out.Body.Columns = append(out.Body.Columns, column)
	}
	out.Body.Seq, err = tx.NewestNumber(ctx)
	return &out, err
}
