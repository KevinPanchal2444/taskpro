package storage

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"
)

const object = "0198f3c1-7a52-7d10-9c1e-5b1f3d7a2f10"

// try goes through all operations. Every storage must answer them in the same way.
func try(t *testing.T, s Store) {
	ctx := t.Context()
	for name, err := range map[string]error{
		"get":       func() error { _, err := s.Get(ctx, object); return err }(),
		"get range": func() error { _, err := s.GetRange(ctx, object, 1, 2); return err }(),
		"head":      func() error { _, err := s.Head(ctx, object); return err }(),
	} {
		if !errors.Is(err, ErrMissing) {
			t.Errorf("%s of nothing: %v", name, err)
		}
	}
	u, err := s.Begin()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.WriteString(u, "a content"); err != nil {
		t.Fatal(err)
	}
	if err := s.Put(ctx, u, object); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(u.Name()); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the upload is still there: %v", err)
	}
	read := func(in io.ReadCloser, err error) string {
		if err != nil {
			t.Fatal(err)
		}
		defer in.Close()
		text, err := io.ReadAll(in)
		if err != nil {
			t.Fatal(err)
		}
		return string(text)
	}
	if got := read(s.Get(ctx, object)); got != "a content" {
		t.Errorf("get: %q", got)
	}
	if got := read(s.GetRange(ctx, object, 2, 4)); got != "cont" {
		t.Errorf("get range: %q", got)
	}
	about, err := s.Head(ctx, object)
	if err != nil || about.Key != object || about.Bytes != 9 || time.Since(about.At).Abs() > time.Minute {
		t.Errorf("head: %+v %v", about, err)
	}
	var all []Info
	if err := s.List(ctx, func(i Info) error { all = append(all, i); return nil }); err != nil || len(all) != 1 || all[0].Key != object || all[0].Bytes != 9 {
		t.Errorf("list: %+v %v", all, err)
	}
	for range 2 {
		if err := s.Delete(ctx, object); err != nil {
			t.Error(err)
		}
	}
	if _, err := s.Get(ctx, object); !errors.Is(err, ErrMissing) {
		t.Errorf("after deleting: %v", err)
	}
	for _, bad := range []string{"", "abc", "../../etc/passwd", `..\..\x`, "0198.x"} {
		if err := s.Delete(ctx, bad); err == nil {
			t.Errorf("%q passes for a object", bad)
		}
	}
}

func TestFolder(t *testing.T) {
	root := t.TempDir()
	s := NewFolder(root)
	try(t, s)
	// What a killed server has left goes, and what is being written at this moment stays. Foreign files are left alone.
	old, err := s.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer old.File.Close()
	if err := os.Chtimes(old.Name(), time.Time{}, time.Now().Add(-25*time.Hour)); err != nil {
		t.Fatal(err)
	}
	current, err := s.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer current.Close()
	if err := os.WriteFile(filepath.Join(root, "lost+found"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := old.File.Close(); err != nil {
		t.Fatal(err)
	}
	if err := s.Clean(time.Now().Add(-24 * time.Hour)); err != nil {
		t.Fatal(err)
	}
	left, err := os.ReadDir(filepath.Join(root, "incoming"))
	if err != nil || len(left) != 1 || left[0].Name() != filepath.Base(current.Name()) {
		t.Errorf("%v %v", left, err)
	}
	if err := s.List(t.Context(), func(i Info) error { t.Errorf("listed: %+v", i); return nil }); err != nil {
		t.Error(err)
	}
}
