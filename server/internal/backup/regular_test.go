package backup

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"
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
	var got []string
	wanted := keep(all, now, 4, 3)
	for _, b := range all {
		if wanted[b.name] {
			got = append(got, b.name)
		}
	}
	want := []string{"2027-03-20 08:30", "2027-03-20 02:30", "2027-03-19 14:30", "2027-03-18 20:30", "2027-03-18 01:00", "2027-03-10 02:30", "2027-02-28 02:30", "2027-01-31 02:30"}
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
		ctx, cancel := context.WithDeadline(t.Context(), begin.Add(60*time.Hour))
		defer cancel()
		at := time.Duration(begin.Local().Hour())*time.Hour + time.Duration(begin.Local().Minute()+150)*time.Minute
		var runs []string
		Every(ctx, slog.New(slog.DiscardHandler), folder, day, at%day, func(context.Context) error {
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
	})
}
