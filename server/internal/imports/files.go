package imports

import (
	"context"
	"errors"
	"io"
	"time"

	"github.com/google/uuid"

	"github.com/KevinPanchal2444/taskpro/server/internal/access"
	"github.com/KevinPanchal2444/taskpro/server/internal/db"
	"github.com/KevinPanchal2444/taskpro/server/internal/db/gen"
	"github.com/KevinPanchal2444/taskpro/server/internal/feed"
	"github.com/KevinPanchal2444/taskpro/server/internal/files"
)

// file brings one file into the storage and then to its task. If it is interrupted in between, the nightly cleaning finds
// the content. A problem is a file that does not come over.
func (r *run) file(ctx context.Context, i *Item, f File, task uuid.UUID) (problem string, err error) {
	if f.Bytes > r.MaxFile {
		return "too_large", nil
	}
	if r.HasRoom != nil && !r.HasRoom(f.Bytes) {
		return "", Failure("storage_full")
	}
	if err := r.beat(ctx); err != nil {
		return "", err
	}
	defer r.alive(ctx)()
	in, err := f.open(ctx)
	if errors.Is(err, errGone) {
		return "gone", nil
	}
	if errors.Is(err, errNotNow) {
		return "not_now", nil
	}
	if err != nil {
		return "", err
	}
	defer in.Close()
	temporary, err := r.Files.Begin()
	if err != nil {
		return "", err
	}
	defer temporary.Close()
	from := &noted{Reader: in}
	content, err := files.Receive(from, temporary, r.MaxFile)
	switch {
	case from.fault != nil && ctx.Err() == nil:
		return "not_now", nil
	case errors.Is(err, files.ErrTooLarge):
		return "too_large", nil
	case errors.Is(err, files.ErrBroken):
		return "broken", nil
	case err != nil:
		return "", err
	}
	id, err := uuid.NewV7()
	if err != nil {
		return "", err
	}
	key := id.String()
	if err := r.Files.Put(ctx, temporary, key); err != nil {
		return "", err
	}
	if f.as != uuid.Nil {
		id = f.as
	}
	add := gen.AddImportedFileParams{ID: id, StorageKey: key, Task: task, Name: files.Name(f.Name), ContentType: content.Type, SizeBytes: content.Bytes, Sha256: content.SHA256[:],
		Turning: int16(content.Turning), CreatedAt: i.known("files", f.Created)} // #nosec G115 -- 1 to 8
	if content.Width > 0 {
		add.Width, add.Height = new(int32(content.Width)), new(int32(content.Height)) // #nosec G115 -- all formats have at most 31 bits
	}
	add.Author, _ = r.externally(f.Author)
	return "", r.DB.Work(ctx, func(tx *db.Tx) error {
		if err := r.begin(ctx, tx); err != nil {
			return refused(err)
		}
		project, err := tx.ProjectOfTask(ctx, task)
		if err != nil {
			return db.Found(err)
		}
		if err := tx.May(ctx, access.FilesWrite, project); err != nil {
			return refused(err)
		}
		known, err := r.items(ctx, tx, "file", []string{f.ID})
		if err != nil || known[f.ID].TargetID != nil { // another run was faster
			return err
		}
		if f.Comment != "" {
			said, err := r.items(ctx, tx, "comment", []string{f.Comment})
			if err != nil {
				return err
			}
			add.Comment = said[f.Comment].TargetID
		}
		if n, err := tx.AddImportedFile(ctx, add); err != nil || n == 0 { // the task is in the bin by now
			return err
		}
		if content.Width > 0 {
			if err := tx.Queue(ctx, files.MakeThumbnail{File: id}); err != nil {
				return err
			}
		}
		if err := r.noteAll(ctx, tx, []note{{Kind: "file", Source: f.ID, Target: &id, Stamp: new("")}}); err != nil {
			return err
		}
		return feed.Add(ctx, tx, r.origin(), feed.FileAdded{Project: project, Task: task, File: id})
	})
}

var (
	errGone   = errors.New("the source does not have the file any more")
	errNotNow = errors.New("the source does not give the file at the moment")
)

// noted remembers that the source broke off, which is no fault of ours.
type noted struct {
	io.Reader
	fault error
}

func (n *noted) Read(p []byte) (int, error) {
	count, err := n.Reader.Read(p)
	if err != nil && !errors.Is(err, io.EOF) {
		n.fault = err
	}
	return count, err
}

// beat says that the run is alive. Without it another one would take over after five minutes.
func (r *run) beat(ctx context.Context) error {
	return r.DB.Work(ctx, func(tx *db.Tx) error {
		if n, err := tx.BeatImport(ctx, gen.BeatImportParams{ID: r.id, Run: r.turn}); err != nil {
			return err
		} else if n == 0 {
			return ErrOver
		}
		return nil
	})
}

// watch beats as long as a run is at work, and stops it a moment after somebody has cancelled it.
func (r *run) watch(ctx context.Context) (context.Context, func()) {
	ctx, stop := context.WithCancelCause(ctx)
	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case <-time.After(10 * time.Second):
				if err := r.beat(ctx); errors.Is(err, ErrOver) {
					stop(ErrOver)
				}
			}
		}
	}()
	return ctx, func() { stop(nil) }
}

// alive beats while something large is on its way, until stop is called.
func (r *run) alive(ctx context.Context) (stop func()) {
	ctx, stop = context.WithCancel(ctx)
	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case <-time.After(time.Minute):
				_ = r.beat(ctx) // the next step notices what is wrong
			}
		}
	}()
	return stop
}
