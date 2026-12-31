package tasks

import (
	"context"
	"errors"
	"slices"

	"github.com/google/uuid"

	"github.com/KevinPanchal2444/taskpro/server/internal/access"
	"github.com/KevinPanchal2444/taskpro/server/internal/db"
	"github.com/KevinPanchal2444/taskpro/server/internal/db/gen"
	"github.com/KevinPanchal2444/taskpro/server/internal/feed"
)

// AttachFiles puts files that this person has uploaded to a task, and to a comment of it if there is one. All or none.
func AttachFiles(ctx context.Context, tx *db.Tx, by feed.Origin, task uuid.UUID, files []uuid.UUID, comment *uuid.UUID) error {
	project, err := tx.ProjectOfTask(ctx, task)
	if err != nil {
		return db.Found(err)
	}
	if err := tx.May(ctx, access.FilesWrite, project); err != nil {
		return err
	}
	files = slices.Compact(slices.SortedFunc(slices.Values(files), func(a, b uuid.UUID) int { return slices.Compare(a[:], b[:]) }))
	attached, err := tx.AttachFiles(ctx, gen.AttachFilesParams{Task: task, Ids: files, Comment: comment})
	if err != nil {
		return done(err)
	}
	if len(attached) != len(files) {
		return access.ErrHidden
	}
	if err := stayed(ctx, tx, task, project); err != nil {
		return err
	}
	var events []feed.Kind
	for _, file := range attached {
		events = append(events, feed.FileAdded{Project: project, Task: task, File: file})
	}
	return feed.Add(ctx, tx, by, events...)
}

// RemoveFile is for the person who uploaded it, and for those who may moderate.
func RemoveFile(ctx context.Context, tx *db.Tx, by feed.Origin, user, id uuid.UUID) error {
	was, err := tx.FileToRemove(ctx, id)
	if err != nil {
		return db.Found(err)
	}
	err = tx.May(ctx, access.CommentsModerate, *was.ProjectID)
	if errors.Is(err, access.ErrForbidden) && was.UploadedBy == user {
		err = tx.May(ctx, access.FilesWrite, *was.ProjectID)
	}
	if err != nil {
		return err
	}
	if n, err := tx.RemoveFile(ctx, id); err != nil {
		return done(err)
	} else if n == 0 {
		return access.ErrHidden
	}
	if err := stayed(ctx, tx, *was.TaskID, *was.ProjectID); err != nil {
		return err
	}
	return feed.Add(ctx, tx, by, feed.FileRemoved{Project: *was.ProjectID, Task: *was.TaskID, File: id})
}
