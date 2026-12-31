package jobs

import (
	"context"
	"encoding/json"
	"errors"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"

	"github.com/KevinPanchal2444/taskpro/server/internal/db"
	"github.com/KevinPanchal2444/taskpro/server/internal/db/gen"
	"github.com/KevinPanchal2444/taskpro/server/internal/feed"
)

// teller finds out who has to be told of some events, and writes it into their inboxes. A second run changes nothing: for
// each event a person has one entry at most.
type teller struct {
	river.WorkerDefaults[feed.FanOut]
	database *db.DB
}

func (t *teller) Work(ctx context.Context, job *river.Job[feed.FanOut]) error {
	return t.database.Work(ctx, func(tx *db.Tx) error {
		events, err := tx.EventsToTell(ctx, gen.EventsToTellParams{Workspace: job.Args.Workspace, First: job.Args.First, Last: job.Args.Last})
		if err != nil {
			return err
		}
		for i, e := range events {
			if e.NowIn != nil {
				events[i].ProjectID = e.NowIn
			}
		}
		told := telling{Tx: tx, workspace: job.Args.Workspace, sees: map[[2]uuid.UUID]bool{}}
		if job.Args.Many {
			err = told.ofMany(ctx, events)
		} else {
			for _, e := range events {
				if err = told.of(ctx, e, job.Args.Mentioned); err != nil {
					break
				}
			}
		}
		if err != nil || len(told.events) == 0 {
			return err
		}
		return feed.Add(ctx, tx, feed.Origin{Workspace: job.Args.Workspace, Via: "system"}, told.events...)
	})
}

type telling struct {
	*db.Tx
	workspace uuid.UUID
	sees      map[[2]uuid.UUID]bool // person and project
	events    []feed.Kind           // for the clients of those who are told
}

// what is about an event that decides whom it concerns.
type what struct {
	Assignee *uuid.UUID `json:"assignee_id"` // of a new task
	Changes  struct {
		Assignee *[2]*uuid.UUID  `json:"assignee_id"`
		Status   json.RawMessage `json:"status_id"`
	} `json:"changes"`
}

// given names the new assignee, if there is one and they still are.
func (t *telling) given(ctx context.Context, e gen.EventsToTellRow, w what) (*uuid.UUID, error) {
	to := w.Assignee
	if w.Changes.Assignee != nil {
		to = w.Changes.Assignee[1]
	}
	if to == nil {
		return nil, nil
	}
	now, err := t.AssigneeNow(ctx, *e.TaskID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil // it is in the bin
	}
	if err != nil || now == nil || *now != *to {
		return nil, err
	}
	return to, nil
}

func (t *telling) of(ctx context.Context, e gen.EventsToTellRow, mentioned []uuid.UUID) error {
	if e.Kind == "project.member_added" {
		return t.tell(ctx, "added_to_project", e, []uuid.UUID{*e.PersonID}, 1)
	}
	if !slices.Contains([]string{"task.created", "task.updated", "comment.created", "comment.updated"}, e.Kind) {
		return nil
	}
	if err := t.LockTelling(ctx, *e.TaskID); err != nil {
		return err
	}
	if _, err := t.AssigneeNow(ctx, *e.TaskID); errors.Is(err, pgx.ErrNoRows) {
		return nil // it is in the bin
	} else if err != nil {
		return err
	}
	var w what
	if err := json.Unmarshal(e.Data, &w); err != nil {
		return err
	}
	// Each person hears of an event once, and the first of these reasons counts.
	if err := t.tell(ctx, "mentioned", e, mentioned, 1); err != nil {
		return err
	}
	if to, err := t.given(ctx, e, w); err != nil {
		return err
	} else if to != nil {
		if err := t.tell(ctx, "assigned", e, []uuid.UUID{*to}, 1); err != nil {
			return err
		}
	}
	kind := ""
	switch {
	case e.Kind == "comment.created":
		kind = "commented"
	case w.Changes.Status != nil:
		kind = "status_changed"
	default:
		return nil
	}
	watchers, err := t.WatchersToTell(ctx, *e.TaskID)
	if err != nil {
		return err
	}
	return t.tell(ctx, kind, e, watchers, 1)
}

// ofMany tells only new assignees, each of them once.
func (t *telling) ofMany(ctx context.Context, events []gen.EventsToTellRow) error {
	type gets struct {
		last  gen.EventsToTellRow
		tasks int32
	}
	var people []uuid.UUID // in the order of the events
	of := map[uuid.UUID]gets{}
	for _, e := range events {
		if e.Kind != "task.updated" {
			continue
		}
		var w what
		if err := json.Unmarshal(e.Data, &w); err != nil {
			return err
		}
		to, err := t.given(ctx, e, w)
		if err != nil {
			return err
		}
		if to != nil {
			if of[*to].tasks == 0 {
				people = append(people, *to)
			}
			of[*to] = gets{e, of[*to].tasks + 1}
		}
	}
	for _, person := range people {
		g := of[person]
		if g.tasks > 1 {
			g.last.TaskID = nil
		}
		if err := t.tell(ctx, "assigned", g.last, []uuid.UUID{person}, g.tasks); err != nil {
			return err
		}
	}
	return nil
}

// tell leaves out whoever did it, and everybody who cannot open the project at this moment.
func (t *telling) tell(ctx context.Context, kind string, e gen.EventsToTellRow, people []uuid.UUID, tasks int32) error {
	var may []uuid.UUID
	for _, person := range people {
		if e.ActorID != nil && person == *e.ActorID {
			continue
		}
		key := [2]uuid.UUID{person, *e.ProjectID}
		sees, asked := t.sees[key]
		if !asked {
			if err := t.ActAs(ctx, gen.ActAsParams{UserID: person, WorkspaceID: t.workspace}); err != nil {
				return err
			}
			var err error
			if sees, err = t.MayOpen(ctx, *e.ProjectID); err != nil {
				return err
			}
			t.sees[key] = sees
		}
		if sees {
			may = append(may, person)
		}
	}
	if err := t.ActAsNobody(ctx); err != nil || len(may) == 0 {
		return err
	}
	told, err := t.Tell(ctx, gen.TellParams{Workspace: t.workspace, Kind: kind, Project: e.ProjectID, Task: e.TaskID, Actor: e.ActorID, Seq: e.Seq, At: e.CreatedAt,
		Tasks: tasks, People: may, Together: kind == "commented" || kind == "status_changed"})
	for _, n := range told {
		t.events = append(t.events, feed.NotificationCreated{Person: n.UserID, Notification: n.ID})
	}
	return err
}
