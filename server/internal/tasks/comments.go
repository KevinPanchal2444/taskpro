package tasks

import (
	"context"
	"errors"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/KevinPanchal2444/taskpro/server/internal/access"
	"github.com/KevinPanchal2444/taskpro/server/internal/db"
	"github.com/KevinPanchal2444/taskpro/server/internal/db/gen"
	"github.com/KevinPanchal2444/taskpro/server/internal/feed"
	"github.com/KevinPanchal2444/taskpro/server/internal/identity"
)

const longestComment = 50_000

func checkComment(body string) error {
	switch {
	case strings.TrimSpace(body) == "":
		return identity.Invalid{{Field: "body", Code: "required", Message: "This needs a value"}}
	case utf8.RuneCountInString(body) > longestComment:
		return identity.Invalid{{Field: "body", Code: "too_long", Message: "Use at most 50,000 characters"}}
	}
	return nil
}

// AddComment writes a comment below a task, in Markdown, with files that this person has uploaded before.
func AddComment(ctx context.Context, tx *db.Tx, by feed.Origin, task uuid.UUID, body string, files []uuid.UUID) (gen.AddCommentRow, error) {
	if err := checkComment(body); err != nil {
		return gen.AddCommentRow{}, err
	}
	project, err := tx.ProjectOfTask(ctx, task)
	if err != nil {
		return gen.AddCommentRow{}, db.Found(err)
	}
	c, err := tx.AddComment(ctx, gen.AddCommentParams{Task: task, Body: body})
	if err != nil {
		return c, done(db.Found(err)) // in the bin nothing can be added
	}
	if len(files) > 0 {
		if err := AttachFiles(ctx, tx, by, task, files, &c.ID); err != nil {
			return c, err
		}
	}
	if err := tx.WatchAsMyself(ctx, task); err != nil {
		return c, done(err)
	}
	if err := stayed(ctx, tx, task, project); err != nil {
		return c, err
	}
	return c, feed.Add(ctx, tx, by, feed.CommentCreated{Project: project, Task: task, Comment: c.ID, Mentioned: mentioned("", body)})
}

// ChangeComment is only for the person who wrote it.
func ChangeComment(ctx context.Context, tx *db.Tx, by feed.Origin, user, id uuid.UUID, body string) (gen.ShowCommentRow, error) {
	was, err := tx.CommentToChange(ctx, id)
	if err != nil {
		return gen.ShowCommentRow{}, db.Found(err)
	}
	if err := tx.May(ctx, access.CommentsWrite, was.ProjectID); err != nil {
		return gen.ShowCommentRow{}, err
	}
	if was.AuthorID != user {
		return gen.ShowCommentRow{}, access.ErrForbidden
	}
	if err := checkComment(body); err != nil {
		return gen.ShowCommentRow{}, err
	}
	if body == was.Body {
		c, err := tx.ShowComment(ctx, id)
		return c, errors.Join(err, feed.ErrUnchanged)
	}
	c, err := tx.ChangeComment(ctx, gen.ChangeCommentParams{ID: id, Body: body})
	if err != nil {
		return gen.ShowCommentRow{}, done(db.Found(err))
	}
	if err := stayed(ctx, tx, was.TaskID, was.ProjectID); err != nil {
		return gen.ShowCommentRow{}, err
	}
	return gen.ShowCommentRow(c), feed.Add(ctx, tx, by, feed.CommentUpdated{Project: was.ProjectID, Task: was.TaskID, Comment: id, Mentioned: mentioned(was.Body, body)})
}

// DeleteComment is for the person who wrote it, and for those who may moderate. Nothing stays of the text, and its files go.
func DeleteComment(ctx context.Context, tx *db.Tx, by feed.Origin, user, id uuid.UUID) error {
	was, err := tx.CommentToChange(ctx, id)
	if err != nil {
		return db.Found(err)
	}
	err = tx.May(ctx, access.CommentsModerate, was.ProjectID)
	if errors.Is(err, access.ErrForbidden) && was.AuthorID == user {
		err = tx.May(ctx, access.CommentsWrite, was.ProjectID)
	}
	if err != nil {
		return err
	}
	files, err := tx.RemoveFilesOfComment(ctx, &id)
	if err != nil {
		return done(err)
	}
	var events []feed.Kind // written at the end, because deleting the comment also changes the stored answer of its author
	for _, file := range files {
		events = append(events, feed.FileRemoved{Project: was.ProjectID, Task: was.TaskID, File: file})
	}
	if n, err := tx.DeleteComment(ctx, id); err != nil {
		return done(err)
	} else if n == 0 {
		return access.ErrHidden
	}
	if err := stayed(ctx, tx, was.TaskID, was.ProjectID); err != nil {
		return err
	}
	return feed.Add(ctx, tx, by, append(events, feed.CommentDeleted{Project: was.ProjectID, Task: was.TaskID, Comment: id})...)
}
