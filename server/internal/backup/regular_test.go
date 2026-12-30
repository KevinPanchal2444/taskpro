package backup

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"filippo.io/age"

	"github.com/KevinPanchal2444/taskpro/server/internal/db/gen"
	"github.com/KevinPanchal2444/taskpro/server/internal/storage"
)

func TestKeep(t *testing.T) {
	now := time.Date(2027, 3, 20, 12, 0, 0, 0, time.Local)
	var all []Backup
	add := func(schema int64, times ...string) {
		for _, text := range times {
			at, err := time.ParseInLocation("2006-01-02 15:04", text, time.Local)
			if err != nil {
				t.Fatal(err)
			}
			all = append(all, Backup{name: text, at: at, manifest: manifest{Schema: schema}})
		}
	}
	add(3, "2027-03-20 08:30", "2027-03-20 02:30", "2027-03-19 14:30", "2027-03-19 08:30", "2027-03-18 20:30", "2027-03-18 02:30")
	add(2, "2027-03-18 01:00", "2027-03-18 00:30") // before the update of that day
	add(2, "2027-03-10 02:30", "2027-03-09 02:30", "2027-02-28 02:30", "2027-02-27 02:30", "2027-01-31 02:30", "2026-12-31 02:30")
	all = append(all, Backup{name: "half", at: now, fault: errNoManifest})
	// Made while the clock was wrong. It stays, and the others stay as without it.
	all = slices.Insert(all, 0, Backup{name: "2030-01-01 00:00", at: now.AddDate(3, 0, 0)})
	for i := range all {
		switch b := &all[i]; b.name {
		case "2027-03-20 08:30":
			b.Missing = []string{"x", "y", "nowhere"}
		case "2027-03-09 02:30":
			b.Files = map[string]stored{"x": {}}
		case "2027-02-27 02:30":
			b.Files = map[string]stored{"x": {}, "y": {}}
		}
	}
	var got []string
	trial := time.Date(2026, 12, 31, 2, 30, 5, 0, time.Local)
	wanted := keep(all, now, &trial, 4, 3)
	for _, b := range all {
		if wanted[b.name] {
			got = append(got, b.name)
		}
	}
	want := []string{"2030-01-01 00:00", "2027-03-20 08:30", "2027-03-20 02:30", "2027-03-19 14:30", "2027-03-18 20:30", "2027-03-18 01:00", "2027-03-10 02:30",
		"2027-03-09 02:30", "2027-02-28 02:30", "2027-02-27 02:30", "2027-01-31 02:30", "2026-12-31 02:30"}
	if !slices.Equal(got, want) {
		t.Errorf("kept %q\nnot  %q", got, want)
	}
}

func TestTimes(t *testing.T) {
	berlin, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		t.Skip(err)
	}
	for _, test := range []struct {
		now        string
		every, at  time.Duration
		last, next string
	}{
		{"2027-03-01 02:29", day, 150 * time.Minute, "2027-02-28 02:30", "2027-03-01 02:30"},
		{"2027-03-01 02:30", day, 150 * time.Minute, "2027-03-01 02:30", "2027-03-02 02:30"},
		{"2027-03-01 01:00", 6 * time.Hour, 150 * time.Minute, "2027-02-28 20:30", "2027-03-01 02:30"},
		{"2027-03-01 21:00", 6 * time.Hour, 150 * time.Minute, "2027-03-01 20:30", "2027-03-02 02:30"},
		{"2027-03-01 01:00", 12 * time.Hour, 23*time.Hour + 59*time.Minute, "2027-02-28 23:59", "2027-03-01 11:59"},
		{"2027-03-27 12:00", day, 180 * time.Minute, "2027-03-27 03:00", "2027-03-28 03:00"}, // that night has 23 hours
		{"2027-10-30 12:00", day, 180 * time.Minute, "2027-10-30 03:00", "2027-10-31 03:00"}, // and this one 25
	} {
		now, _ := time.ParseInLocation("2006-01-02 15:04", test.now, berlin)
		last, next := times(now, test.every, test.at)
		if got := last.Format("2006-01-02 15:04") + ", " + next.Format("2006-01-02 15:04"); got != test.last+", "+test.next {
			t.Errorf("at %s, every %v: %s", test.now, test.every, got)
		}
	}
	for text, ok := range map[string]bool{"24h": true, "6h": true, "1h": true, "5h": false, "48h": false, "30m": false, "0s": false, "-1h": false, "x": false} {
		if _, err := ParseEvery(text); (err == nil) != ok {
			t.Errorf("--every %s: %v", text, err)
		}
	}
}

func TestEvery(t *testing.T) {
	folder := t.TempDir()
	synctest.Test(t, func(t *testing.T) {
		begin := time.Now() // midnight in UTC
		wrong := begin.AddDate(3, 0, 0).UTC().Format(form)
		write(t, filepath.Join(folder, wrong, manifestName), "{}") // made while the clock was wrong
		var log strings.Builder
		ctx, cancel := context.WithDeadline(t.Context(), begin.Add(60*time.Hour))
		defer cancel()
		at := time.Duration(begin.Local().Hour())*time.Hour + time.Duration(begin.Local().Minute()+150)*time.Minute
		var runs []string
		Every(ctx, slog.New(slog.NewTextHandler(&log, nil)), folder, day, at%day, func(context.Context) error {
			now := time.Now()
			runs = append(runs, fmt.Sprint(now.Sub(begin)))
			if len(runs) == 2 {
				return errors.New("the disk is full")
			}
			write(t, filepath.Join(folder, now.UTC().Format(form), manifestName), "{}")
			return nil
		})
		// At once, because there is none; at the time; an hour after the fault; and at the time again.
		if got := strings.Join(runs, " "); got != "0s 2h30m0s 3h30m0s 26h30m0s 50h30m0s" {
			t.Errorf("ran after %s", got)
		}
		if !strings.Contains(log.String(), "level=WARN") || !strings.Contains(log.String(), wrong) {
			t.Errorf("nothing names the backup in the future: %s", &log)
		}
	})
}

// The clock was wrong once, or is wrong now: nobody but the administrator knows which backup is the newest.
func TestLatestInTheFuture(t *testing.T) {
	const wrong, night, before = "2030-01-01T00-00-00Z", "2027-03-01T02-30-00Z", "2027-02-28T02-30-00Z"
	folder := t.TempDir()
	root, err := Place{Folder: folder}.open()
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	write(t, filepath.Join(folder, wrong, manifestName), "{}")
	for _, test := range []struct{ name, which, want string }{
		{"", "latest", "There is no other one"},
		{before, "latest", "before now is " + before},
		{night, "latest", "before now is " + night},
		{"", wrong, ""},
		{"", night, ""},
	} {
		if test.name != "" {
			write(t, filepath.Join(folder, test.name, manifestName), "{}")
		}
		b, err := choose(root, noon, test.which)
		if test.want == "" && (err != nil || b.name != test.which) || test.want != "" && (err == nil || !strings.Contains(err.Error(), wrong) || !strings.Contains(err.Error(), test.want)) {
			t.Errorf("%s: %q %v", test.which, b.name, err)
		}
	}
	if b, err := choose(root, noon.Add(-9*time.Hour-32*time.Minute), "latest"); err == nil { // 02:28, all is well up to the first one
		t.Errorf("%q", b.name)
	}
	if made, ahead, err := Newest(folder, noon.Add(-9*time.Hour-32*time.Minute)); err != nil || made.Format(form) != night || !slices.Equal(ahead, []string{wrong}) {
		t.Errorf("two minutes are no fault of the clock: %v %v %v", made, ahead, err)
	}
}

// An administrator removes a damaged file, as the program says, and the next backup stores it again. An encrypted one then
// has another checksum than in the backups from before.
func TestNewestChecksumCounts(t *testing.T) {
	p := Place{Folder: t.TempDir(), Files: t.TempDir()}
	root, err := p.open()
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	name, err := storage.Place(kept)
	if err != nil {
		t.Fatal(err)
	}
	name = "files/" + name
	write(t, filepath.Join(p.Folder, name), "same size")
	with := func(sum string) Backup {
		return Backup{manifest: manifest{Files: map[string]stored{kept: {name, 9, sum}}}}
	}
	b := Backup{manifest: manifest{Files: map[string]stored{}}}
	if err := p.copyFiles(t.Context(), root, &b, []gen.StoredFilesRow{{StorageKey: kept}}, []Backup{with("new"), with("old")}); err != nil || b.Files[kept].SHA256 != "new" {
		t.Errorf("%v %v", b.Files, err)
	}
}

// Whoever has lost the private key makes a new pair. From then on nothing may need the old one.
func TestNewKeyStoresFilesAgain(t *testing.T) {
	p := Place{Folder: t.TempDir(), Files: t.TempDir()}
	root, err := p.open()
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	name, err := storage.Place(kept)
	if err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(p.Files, name), "ours")
	sum := sha256.Sum256([]byte("ours"))
	var before []Backup
	for range 2 {
		key, err := age.GenerateHybridIdentity()
		if err != nil {
			t.Fatal(err)
		}
		p.PublicKey = key.Recipient().String()
		b := Backup{manifest: manifest{Files: map[string]stored{}}}
		if err := p.copyFiles(t.Context(), root, &b, []gen.StoredFilesRow{{StorageKey: kept, Sha256: sum[:]}}, before); err != nil {
			t.Fatal(err)
		}
		file, err := root.Open(b.Files[kept].Path)
		if err != nil {
			t.Fatal(err)
		}
		plain, err := age.Decrypt(file, key)
		if err != nil {
			t.Fatalf("the key of the backup does not open its file: %v", err)
		}
		if content, err := io.ReadAll(plain); err != nil || string(content) != "ours" {
			t.Errorf("%q %v", content, err)
		}
		_ = file.Close()
		before = append(before, b)
	}
}
