package files

import (
	"bytes"
	"context"
	"strings"

	"github.com/google/uuid"

	"github.com/KevinPanchal2444/taskpro/server/internal/storage"
)

// MakeThumbnail is the job that makes the preview of a picture.
type MakeThumbnail struct {
	File uuid.UUID `json:"file"`
}

func (MakeThumbnail) Kind() string  { return "make_thumbnail" }
func (MakeThumbnail) Queue() string { return "pictures" } // one at a time, because each may need much memory
func (MakeThumbnail) Priority() int { return 1 }

const preview = "-preview"

// ThumbnailKey is where the preview of a content lies.
func ThumbnailKey(key string) string { return key + preview }

// Original is the key of the content to which something in the storage belongs.
func Original(key string) string { return strings.TrimSuffix(key, preview) }

// Store puts something that is in memory into the storage.
func Store(ctx context.Context, to storage.Store, key string, content []byte) error {
	u, err := to.Begin()
	if err != nil {
		return err
	}
	defer u.Close()
	if _, err := bytes.NewReader(content).WriteTo(u); err != nil {
		return err
	}
	return to.Put(ctx, u, key)
}
