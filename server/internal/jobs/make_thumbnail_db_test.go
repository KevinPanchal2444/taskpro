package jobs

import (
	"bytes"
	"errors"
	"image"
	"image/png"
	"os"
	"testing"

	"github.com/google/uuid"
	"github.com/riverqueue/river"

	"github.com/KevinPanchal2444/taskpro/server/internal/files"
	"github.com/KevinPanchal2444/taskpro/server/internal/storage"
)

func TestMakingAThumbnail(t *testing.T) {
	w := newWorld(t, "jobs_thumbnail")
	var picture bytes.Buffer
	if err := png.Encode(&picture, image.NewGray(image.Rect(0, 0, 960, 480))); err != nil {
		t.Fatal(err)
	}
	huge, err := os.ReadFile("../../../testdata/uploads/huge.png")
	if err != nil {
		t.Fatal(err)
	}
	job := &thumbnails{database: w.database, contents: w.contents}
	try := func(content []byte) (id uuid.UUID, err error) {
		t.Helper()
		id = uuid.New()
		w.exec("insert into files (id, workspace_id, uploaded_by, name, content_type, size_bytes, sha256, storage_key, turning) values ('" + id.String() + "', '" + space + "', '" + ann + "', 'x', 'image/png', 1, sha256('x'), '" + id.String() + "', 6)")
		if content != nil {
			if err := files.Store(t.Context(), w.contents, id.String(), content); err != nil {
				t.Fatal(err)
			}
		}
		return id, job.Work(t.Context(), &river.Job[files.MakeThumbnail]{Args: files.MakeThumbnail{File: id}})
	}
	noted := func(id uuid.UUID) string {
		return w.text("select has_thumbnail::text from files where id = '" + id.String() + "'")
	}

	id, err := try(picture.Bytes())
	if err != nil || noted(id) != "true" {
		t.Fatal(err, noted(id))
	}
	small, err := w.contents.Get(t.Context(), files.ThumbnailKey(id.String()))
	if err != nil {
		t.Fatal(err)
	}
	defer small.Close()
	if about, _, err := image.DecodeConfig(small); err != nil || about.Width != 240 || about.Height != 480 { // turned
		t.Errorf("%+v %v", about, err)
	}

	// Nothing to do a second time, for a file that is gone, and for a picture too large to open. None of them is tried again.
	var needless notNeeded
	again := job.Work(t.Context(), &river.Job[files.MakeThumbnail]{Args: files.MakeThumbnail{File: id}})
	missing := job.Work(t.Context(), &river.Job[files.MakeThumbnail]{Args: files.MakeThumbnail{File: uuid.New()}})
	tooLarge, refused := try(huge)
	for name, err := range map[string]error{"again": again, "missing": missing, "too large": refused} {
		if !errors.As(err, &needless) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if noted(tooLarge) != "false" {
		t.Error("a preview is noted that is not there")
	}
	var lost fault
	if _, err := try(nil); !errors.As(err, &lost) || !lost.final {
		t.Errorf("a lost content: %v", err)
	}
	if err := w.contents.List(t.Context(), func(i storage.Info) error {
		if i.Key == files.ThumbnailKey(tooLarge.String()) {
			t.Error("a preview of the picture that is too large")
		}
		return nil
	}); err != nil {
		t.Error(err)
	}
}
