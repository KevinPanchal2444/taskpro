package http

import (
	"context"
	"errors"
	"strconv"
	"time"

	"github.com/google/uuid"

	"github.com/KevinPanchal2444/taskpro/server/internal/access"
	"github.com/KevinPanchal2444/taskpro/server/internal/db"
	"github.com/KevinPanchal2444/taskpro/server/internal/db/gen"
	"github.com/KevinPanchal2444/taskpro/server/internal/feed"
	"github.com/KevinPanchal2444/taskpro/server/internal/tasks"
)

func (s *Server) commentEndpoints() {
	read(s, "/tasks/{id}/comments", access.ProjectRead, commentsOfTask)
	create(s, "/tasks/{id}/comments", access.CommentsWrite, []access.Permission{access.CommentsWrite, access.FilesWrite}, s.addComment)
	changeIf(s, "PATCH", "/comments/{id}", []access.Permission{access.CommentsWrite}, s.changeComment)
	changeIf(s, "DELETE", "/comments/{id}", []access.Permission{access.CommentsWrite, access.CommentsModerate}, func(ctx context.Context, tx *db.Tx, in *struct {
		ID uuid.UUID `path:"id"`
	}) (*struct{}, error) {
		return nil, tasks.DeleteComment(ctx, tx, s.sentFrom(ctx), answerOf(ctx).session.UserID, in.ID)
	})
	read(s, "/tasks/{id}/history", access.ProjectRead, historyOfTask)
}

type commentItem struct {
	ID             uuid.UUID  `json:"id"`
	TaskID         uuid.UUID  `json:"task_id"`
	AuthorID       uuid.UUID  `json:"author_id"`
	ExternalAuthor *string    `json:"external_author" doc:"Name from the old system, for an imported comment whose author has no account"`
	Body           string     `json:"body" doc:"Markdown"`
	CreatedAt      time.Time  `json:"created_at"`
	EditedAt       *time.Time `json:"edited_at" doc:"null: never changed"`
}

type comment struct {
	Body commentItem
}

func commentOf(c gen.ShowCommentRow) commentItem {
	c.CreatedAt, c.EditedAt = c.CreatedAt.UTC(), inUTC(c.EditedAt)
	return commentItem(c)
}

type commentList struct {
	Body List[commentItem]
}

// pageBytes ends a page of comments early. 200 of the longest ones would be 40 MB.
const pageBytes = 2 << 20

func commentsOfTask(ctx context.Context, tx *db.Tx, in *struct {
	ID uuid.UUID `path:"id"`
	Page
}) (*commentList, error) {
	after, err := in.after(uuid.Nil)
	if err != nil {
		return nil, err
	}
	rows, err := tx.CommentsOfTask(ctx, gen.CommentsOfTaskParams{Task: in.ID, After: after, Most: in.Limit, MostBytes: pageBytes})
	if err != nil {
		return nil, err
	}
	var out commentList
	bytes := 0
	for _, r := range rows {
		bytes += len(r.Body)
		out.Body.Items = append(out.Body.Items, commentOf(gen.ShowCommentRow(r)))
		after = r.ID
	}
	if bytes >= pageBytes {
		in.Limit = 0 // there may be more, although the page is not full
	}
	out.Body.NextCursor = in.next(len(rows), after)
	out.Body.Seq, err = tx.NewestNumber(ctx)
	return &out, err
}

func (s *Server) addComment(ctx context.Context, tx *db.Tx, in *struct {
	ID   uuid.UUID `path:"id"`
	Body struct {
		Body    string      `json:"body" doc:"Markdown, 50,000 characters at most"`
		FileIDs []uuid.UUID `json:"file_ids,omitempty" maxItems:"100" doc:"Uploads that belong to this comment"`
	}
}) (*comment, error) {
	c, err := tasks.AddComment(ctx, tx, s.sentFrom(ctx), in.ID, in.Body.Body, in.Body.FileIDs)
	if err != nil {
		return nil, err
	}
	return &comment{commentOf(gen.ShowCommentRow(c))}, nil
}

func (s *Server) changeComment(ctx context.Context, tx *db.Tx, in *struct {
	ID   uuid.UUID `path:"id"`
	Body struct {
		Body string `json:"body"`
	}
}) (*comment, error) {
	c, err := tasks.ChangeComment(ctx, tx, s.sentFrom(ctx), answerOf(ctx).session.UserID, in.ID, in.Body.Body)
	if err != nil && !errors.Is(err, feed.ErrUnchanged) {
		return nil, err
	}
	return &comment{commentOf(c)}, err
}

type taskHistory struct {
	Body List[feed.Event]
}

func historyOfTask(ctx context.Context, tx *db.Tx, in *struct {
	ID     uuid.UUID `path:"id"`
	Limit  int32     `query:"limit" minimum:"1" maximum:"200" default:"50"`
	Cursor string    `query:"cursor" doc:"next_cursor of the page before"`
}) (*taskHistory, error) {
	var after int64
	if in.Cursor != "" {
		var err error
		if after, err = strconv.ParseInt(in.Cursor, 10, 64); err != nil {
			return nil, Fault{Code: ValidationFailed, Fields: []FieldFault{{"cursor", "invalid", "This is not a cursor from this list"}}}
		}
	}
	rows, err := tx.HistoryOfTask(ctx, gen.HistoryOfTaskParams{Task: in.ID, After: after, Most: in.Limit})
	if err != nil {
		return nil, err
	}
	var out taskHistory
	for _, r := range rows {
		out.Body.Items = append(out.Body.Items, feed.Event{Seq: r.Seq, Kind: r.Kind, At: r.CreatedAt.UTC(), ActorID: r.ActorID, Via: r.Via, ProjectID: r.ProjectID,
			TaskID: r.TaskID, PersonID: r.PersonID, SubjectID: r.SubjectID, Version: r.SubjectVersion, Data: r.Data})
		after = r.Seq
	}
	if len(rows) == int(in.Limit) {
		next := strconv.FormatInt(after, 10) // perhaps the next page is empty
		out.Body.NextCursor = &next
	}
	out.Body.Seq, err = tx.NewestNumber(ctx)
	return &out, err
}
