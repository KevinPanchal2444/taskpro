// Package storage keeps the contents of files, in a folder or in an S3-compatible storage. A content never changes.
package storage

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"
)

// ErrMissing says that there is no content with this key.
var ErrMissing = errors.New("there is no such file in the storage")

// Store holds contents by their key.
type Store interface {
	// Put gives a finished upload its name. The upload is gone afterwards, also if this fails.
	Put(ctx context.Context, u *Upload, key string) error
	Get(ctx context.Context, key string) (io.ReadCloser, error)
	GetRange(ctx context.Context, key string, from, length int64) (io.ReadCloser, error)
	Head(ctx context.Context, key string) (Info, error)
	// List calls each with everything there is, in no particular order, until each gives back an error.
	List(ctx context.Context, each func(Info) error) error
	// Delete is content if the key is gone already.
	Delete(ctx context.Context, key string) error
	// Begin opens a place for an upload that has no name yet. It lies on the disk of the server in any case.
	Begin() (*Upload, error)
	// Clean removes the uploads that a killed server has left before this time.
	Clean(before time.Time) error
}

type Info struct {
	Key   string
	Bytes int64
	At    time.Time // when it was put there
}

// Upload is a file without a name that is being written. Close removes it, unless Put has taken it.
type Upload struct {
	*os.File
	taken bool
}

func (u *Upload) Close() error {
	if u.taken {
		return nil
	}
	u.taken = true
	return errors.Join(u.File.Close(), os.Remove(u.Name()))
}

// incoming is the folder of the uploads that have no name yet.
type incoming string

func (i incoming) Begin() (*Upload, error) {
	if err := os.MkdirAll(string(i), 0o700); err != nil {
		return nil, err
	}
	file, err := os.CreateTemp(string(i), "upload-*")
	if err != nil {
		return nil, err
	}
	return &Upload{File: file}, nil
}

func (i incoming) Clean(before time.Time) error {
	left, err := filepath.Glob(filepath.Join(string(i), "upload-*"))
	if err != nil {
		return err
	}
	var faults []error
	for _, at := range left {
		if info, err := os.Stat(at); err == nil && info.ModTime().Before(before) {
			faults = append(faults, os.Remove(at))
		}
	}
	return errors.Join(faults...)
}

// Place is where a content lies: below the first four letters of its key, because folders with very many files are slow.
// Backups use the same places.
func Place(key string) (string, error) {
	if len(key) < 5 || strings.ContainsAny(key, `/\.`) {
		return "", fmt.Errorf("%q cannot be the name of a stored file", key)
	}
	return path.Join(key[:2], key[2:4], key), nil
}

// Folder is a storage on the disk of the server.
type Folder struct {
	incoming // on the same disk, so that giving a name copies nothing
	root     string
}

func NewFolder(root string) *Folder { return &Folder{incoming(filepath.Join(root, "incoming")), root} }

func (f *Folder) at(key string) (string, error) {
	place, err := Place(key)
	return filepath.Join(f.root, filepath.FromSlash(place)), err
}

func (f *Folder) Put(_ context.Context, u *Upload, key string) error {
	defer u.Close()
	to, err := f.at(key)
	if err != nil {
		return err
	}
	// First on the disk and then named: a power cut must not leave a name without its content.
	if err := u.Sync(); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(to), 0o700); err != nil {
		return err
	}
	from := u.Name()
	if err := u.File.Close(); err != nil {
		return err
	}
	u.taken = true
	if err := os.Rename(from, to); err != nil {
		return errors.Join(err, os.Remove(from))
	}
	return syncFolder(filepath.Dir(to))
}

func (f *Folder) open(key string) (*os.File, error) {
	at, err := f.at(key)
	if err != nil {
		return nil, err
	}
	file, err := os.Open(at) // #nosec G304 -- Place lets no slash and no dot through
	if errors.Is(err, fs.ErrNotExist) {
		return nil, ErrMissing
	}
	return file, err
}

func (f *Folder) Get(_ context.Context, key string) (io.ReadCloser, error) {
	file, err := f.open(key)
	if err != nil {
		return nil, err // not file: a nil pointer in an interface is not nil
	}
	return file, nil
}

func (f *Folder) GetRange(_ context.Context, key string, from, length int64) (io.ReadCloser, error) {
	file, err := f.open(key)
	if err != nil {
		return nil, err
	}
	return struct {
		io.Reader
		io.Closer
	}{io.NewSectionReader(file, from, length), file}, nil
}

func (f *Folder) Head(_ context.Context, key string) (Info, error) {
	at, err := f.at(key)
	if err != nil {
		return Info{}, err
	}
	info, err := os.Stat(at)
	if errors.Is(err, fs.ErrNotExist) {
		return Info{}, ErrMissing
	}
	if err != nil {
		return Info{}, err
	}
	return Info{key, info.Size(), info.ModTime()}, nil
}

func (f *Folder) List(ctx context.Context, each func(Info) error) error {
	return filepath.WalkDir(f.root, func(at string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return errors.Join(err, ctx.Err())
		}
		info, err := entry.Info()
		if errors.Is(err, fs.ErrNotExist) { // deleted at this moment
			return nil
		}
		if err != nil {
			return err
		}
		key := entry.Name()
		place, err := Place(key)
		if err != nil || at != filepath.Join(f.root, filepath.FromSlash(place)) {
			return nil // somebody else has put it there, or it is an upload
		}
		return each(Info{key, info.Size(), info.ModTime()})
	})
}

func (f *Folder) Delete(_ context.Context, key string) error {
	at, err := f.at(key)
	if err != nil {
		return err
	}
	if err := os.Remove(at); !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}
