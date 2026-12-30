package jobs

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"

	"github.com/KevinPanchal2444/taskpro/server/internal/db"
	"github.com/KevinPanchal2444/taskpro/server/internal/db/gen"
	"github.com/KevinPanchal2444/taskpro/server/internal/files"
	"github.com/KevinPanchal2444/taskpro/server/internal/storage"
)

// thumbnails makes the preview of a picture after its upload.
type thumbnails struct {
	river.WorkerDefaults[files.MakeThumbnail]
	database *db.DB
	contents storage.Store
}

func (t *thumbnails) Work(ctx context.Context, job *river.Job[files.MakeThumbnail]) error {
	var picture gen.PictureOfRow
	err := t.database.Work(ctx, func(tx *db.Tx) (err error) {
		picture, err = tx.PictureOf(ctx, job.Args.File)
		return err
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return notNeeded("it is gone or has one")
	}
	if err != nil {
		return err
	}
	content, err := t.contents.Get(ctx, picture.StorageKey)
	if errors.Is(err, storage.ErrMissing) {
		return fault{"the storage has lost the picture", true}
	}
	if err != nil {
		return err
	}
	defer content.Close()
	small, err := files.Preview(ctx, content, int(picture.Turning), files.PreviewSide, false)
	if errors.Is(err, files.ErrNoPreview) {
		return notNeeded("no preview can be made of it")
	}
	if err != nil {
		return err
	}
	if err := files.Store(ctx, t.contents, files.ThumbnailKey(picture.StorageKey), small); err != nil {
		return err
	}
	return t.database.Work(ctx, func(tx *db.Tx) error { return tx.NoteThumbnail(ctx, job.Args.File) })
}
