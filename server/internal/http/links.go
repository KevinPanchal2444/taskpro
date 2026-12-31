package http

import (
	"context"

	"github.com/google/uuid"

	"github.com/KevinPanchal2444/taskpro/server/internal/access"
	"github.com/KevinPanchal2444/taskpro/server/internal/db"
	"github.com/KevinPanchal2444/taskpro/server/internal/feed"
	"github.com/KevinPanchal2444/taskpro/server/internal/tasks"
)

func (s *Server) linkEndpoints() {
	needs := []access.Permission{access.TasksEdit} // in one of the two projects, and reading in the other
	changeIf(s, "POST", "/tasks/{id}/links", needs, s.linkTask)
	changeIf(s, "DELETE", "/links/{id}", needs, s.unlinkTask)
}

type linkItem struct {
	ID   uuid.UUID `json:"id"`
	Kind string    `json:"kind" enum:"blocks,blocked_by,relates,duplicates,duplicated_by" doc:"As this task sees it"`
	Task TaskItem  `json:"task" doc:"The other one"`
}

// linksOf leaves out what the person cannot see, and what is in the bin.
func linksOf(ctx context.Context, tx *db.Tx, id uuid.UUID) ([]linkItem, error) {
	rows, err := tx.LinksOf(ctx, id)
	if err != nil {
		return nil, err
	}
	links := map[uuid.UUID][]linkItem{} // by the other task, which can have several
	others := []uuid.UUID{}
	for _, r := range rows {
		other := r.ToTaskID
		if other == id {
			other = r.FromTaskID
		}
		if links[other] == nil {
			others = append(others, other)
		}
		links[other] = append(links[other], linkItem{ID: r.ID, Kind: tasks.SeenFrom(id, r.FromTaskID, r.Kind)})
	}
	items, err := taskItems(ctx, tx, others)
	all := []linkItem{}
	for _, item := range items {
		if item.DeletedAt != nil {
			continue
		}
		for _, l := range links[item.ID] {
			l.Task = item
			all = append(all, l)
		}
	}
	return all, err
}

func (s *Server) linkTask(ctx context.Context, tx *db.Tx, in *struct {
	ID   uuid.UUID `path:"id"`
	Body struct {
		Kind   string    `json:"kind" enum:"blocks,blocked_by,relates,duplicates,duplicated_by" doc:"As the task of the path sees it"`
		TaskID uuid.UUID `json:"task_id" doc:"The other one, in any project that the person can see"`
	}
}) (*task, error) {
	events, err := tasks.Link(ctx, tx, in.ID, in.Body.TaskID, in.Body.Kind)
	if err != nil {
		return nil, err
	}
	return s.showChanged(ctx, tx, in.ID, events...)
}

func (s *Server) unlinkTask(ctx context.Context, tx *db.Tx, in *struct {
	ID uuid.UUID `path:"id"`
}) (*struct{}, error) {
	events, err := tasks.Unlink(ctx, tx, in.ID)
	if err != nil {
		return nil, err
	}
	return nil, feed.Add(ctx, tx, s.sentFrom(ctx), events...)
}
