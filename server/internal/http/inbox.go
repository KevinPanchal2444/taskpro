package http

import (
	"context"
	"encoding/json"
	"time"

	"github.com/google/uuid"

	"github.com/KevinPanchal2444/taskpro/server/internal/access"
	"github.com/KevinPanchal2444/taskpro/server/internal/db"
	"github.com/KevinPanchal2444/taskpro/server/internal/db/gen"
	"github.com/KevinPanchal2444/taskpro/server/internal/feed"
	"github.com/KevinPanchal2444/taskpro/server/internal/tasks"
)

func (s *Server) inboxEndpoints() {
	const watch, why = "/tasks/{id}/watchers/{user_id}", "the page of the task reads its watchers when it opens"
	s.withoutEvent["PUT "+inWorkspace+watch] = why
	endpointAsking(s, "PUT", watch, access.ProjectRead, []access.Permission{access.ProjectRead, access.TasksEdit}, s.DB.Change, place(watchTask), watchTask)
	changeWithoutEvent(s, "DELETE", "/tasks/{id}/watchers/me", access.ProjectRead, why, func(ctx context.Context, tx *db.Tx, in *struct {
		ID uuid.UUID `path:"id"`
	}) (*struct{}, error) {
		return nil, tasks.StopWatching(ctx, tx, in.ID)
	})
	read(s, "/notifications", access.WorkspaceRead, notifications)
	read(s, "/notifications/count", access.WorkspaceRead, func(ctx context.Context, tx *db.Tx, _ *struct{}) (*unreadCount, error) {
		var out unreadCount
		var err error
		if out.Body.Unread, err = tx.CountUnread(ctx); err != nil {
			return nil, err
		}
		out.Body.Seq, err = tx.NewestNumber(ctx)
		return &out, err
	})
	change(s, "POST", "/notifications/read", access.WorkspaceRead, s.readNotifications)
	read(s, "/notification-settings", access.WorkspaceRead, func(ctx context.Context, tx *db.Tx, _ *struct{}) (*notificationSettings, error) {
		row, err := tx.MailSettings(ctx)
		var out notificationSettings
		out.Body.Mail = mailSettings(row)
		return &out, err
	})
	changeWithoutEvent(s, "PUT", "/notification-settings", access.WorkspaceRead, "only this person has them, on a page that reads them when it opens",
		func(ctx context.Context, tx *db.Tx, in *notificationSettings) (*struct{}, error) {
			mail, err := json.Marshal(in.Body.Mail)
			if err != nil {
				return nil, err
			}
			return nil, tx.SaveMailSettings(ctx, mail)
		})
}

type notificationSettings struct {
	Body struct {
		Mail mailSettings `json:"mail" doc:"What comes by mail when it has been unread for ten minutes. The inbox shows everything"`
	}
}

type mailSettings struct {
	Mentioned      bool `json:"mentioned"`
	Assigned       bool `json:"assigned"`
	Commented      bool `json:"commented"`
	StatusChanged  bool `json:"status_changed"`
	Reminders      bool `json:"reminders" doc:"What is due tomorrow or overdue"`
	AddedToProject bool `json:"added_to_project"`
}

func watchTask(ctx context.Context, tx *db.Tx, in *struct {
	ID     uuid.UUID `path:"id"`
	UserID uuid.UUID `path:"user_id" doc:"Oneself, or with tasks.edit somebody else who can see the project"`
}) (*struct{}, error) {
	return nil, tasks.Watch(ctx, tx, answerOf(ctx).session.UserID, in.UserID, in.ID)
}

type notification struct {
	ID        uuid.UUID  `json:"id"`
	Kind      string     `json:"kind" enum:"assigned,mentioned,commented,status_changed,due_soon,overdue,added_to_project"`
	ActorID   *uuid.UUID `json:"actor_id" nullable:"true" doc:"Who did it. null: nobody, such as for a reminder"`
	ProjectID *uuid.UUID `json:"project_id" nullable:"true"`
	Task      *TaskItem  `json:"task,omitempty" doc:"The task as it is now. Absent: it is about a project, or about several tasks"`
	Tasks     int32      `json:"tasks" doc:"How many tasks somebody was given at once"`
	CommentID *uuid.UUID `json:"comment_id" nullable:"true"`
	Quote     string     `json:"quote" doc:"The beginning of the comment, in Markdown, with @ for each person"`
	CreatedAt time.Time  `json:"created_at"`
	ReadAt    *time.Time `json:"read_at"`
}

type notificationList struct {
	Body List[notification]
}

type unreadCount struct {
	Body struct {
		Unread int64 `json:"unread" doc:"1000 means that many or more"`
		Seq    int64 `json:"seq" doc:"Number of the newest event"`
	}
}

func notifications(ctx context.Context, tx *db.Tx, in *struct {
	Page
	Unread bool `query:"unread" doc:"Only what has not been read"`
}) (*notificationList, error) {
	before, err := in.after(uuid.Max)
	if err != nil {
		return nil, err
	}
	rows, err := tx.Notifications(ctx, gen.NotificationsParams{Before: before, Unread: in.Unread, Most: in.Limit})
	if err != nil {
		return nil, err
	}
	var ids []uuid.UUID
	for _, r := range rows {
		if r.TaskID != nil {
			ids = append(ids, *r.TaskID)
		}
	}
	items, err := taskItems(ctx, tx, ids)
	if err != nil {
		return nil, err
	}
	byID := map[uuid.UUID]*TaskItem{}
	for i := range items {
		byID[items[i].ID] = &items[i]
	}
	var out notificationList
	for _, r := range rows {
		n := notification{ID: r.ID, Kind: r.Kind, ActorID: r.ActorID, ProjectID: r.ProjectID, Tasks: r.Tasks, CommentID: r.CommentID, Quote: r.Quote,
			CreatedAt: r.CreatedAt.UTC(), ReadAt: inUTC(r.ReadAt)}
		if r.TaskID != nil {
			n.Task = byID[*r.TaskID]
		}
		out.Body.Items = append(out.Body.Items, n)
		before = r.ID
	}
	out.Body.NextCursor = in.next(len(rows), before)
	out.Body.Seq, err = tx.NewestNumber(ctx)
	return &out, err
}

type readAnswer struct {
	Body struct {
		At *time.Time `json:"at" doc:"Send it as undo to take this back. null: there was nothing to mark"`
	}
}

// mostNamed is how many an event names. After more of them, clients read the whole inbox again.
const mostNamed = 200

func (s *Server) readNotifications(ctx context.Context, tx *db.Tx, in *struct {
	Body struct {
		IDs    []uuid.UUID `json:"ids,omitempty" maxItems:"200"`
		TaskID *uuid.UUID  `json:"task_id,omitempty" doc:"All about this task"`
		All    bool        `json:"all,omitempty"`
		Undo   *time.Time  `json:"undo,omitempty" doc:"The time in the answer of the request that is taken back"`
	}
}) (*readAnswer, error) {
	b := in.Body
	sent := 0
	for _, is := range []bool{b.IDs != nil, b.TaskID != nil, b.All, b.Undo != nil} {
		if is {
			sent++
		}
	}
	if sent != 1 {
		return nil, Fault{Code: ValidationFailed, Fields: []FieldFault{{"ids", "required", "Send one of ids, task_id, all and undo"}}}
	}
	var out readAnswer
	var ids []uuid.UUID
	var err error
	if b.Undo != nil {
		ids, err = tx.UnreadNotifications(ctx, *b.Undo)
	} else {
		var rows []gen.ReadNotificationsRow
		rows, err = tx.ReadNotifications(ctx, gen.ReadNotificationsParams{Everything: b.All, Ids: b.IDs, Task: b.TaskID})
		for _, r := range rows {
			ids, out.Body.At = append(ids, r.ID), inUTC(r.ReadAt)
		}
	}
	if err != nil {
		return nil, err
	}
	if len(ids) == 0 {
		return &out, feed.ErrUnchanged
	}
	if len(ids) > mostNamed {
		ids = nil
	}
	return &out, feed.Add(ctx, tx, s.sentFrom(ctx), feed.NotificationRead{Person: answerOf(ctx).session.UserID, IDs: ids})
}
