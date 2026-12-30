package backup

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"path"
	"slices"
	"time"

	"github.com/KevinPanchal2444/taskpro/server/internal/db/gen"
)

const (
	day       = 24 * time.Hour
	trialsGap = 7*day - time.Hour // a night does not always come after exactly 24 hours
)

// Run makes a backup, notes it in the database, once a week tries it out, and removes old ones, also if the trial fails:
// otherwise the disk would fill until nothing works any more.
func (p Place) Run(ctx context.Context, now time.Time, days, months int) error {
	if err := p.removeHalves(ctx); err != nil { // a backup is worth more than the space
		p.Log.Warn("what a killed backup or restore has left could not be removed", "error", err.Error())
	}
	b, err := p.MakeAndNote(ctx, now)
	if err != nil {
		return err
	}
	var last *time.Time
	err = p.Owner.Inside(ctx, p.Owner.Name(), func(q *gen.Queries) (err error) { last, err = q.LastTrial(ctx); return err })
	if err != nil {
		return err
	}
	if last == nil || now.Sub(*last) >= trialsGap || last.After(now.Add(tolerance)) { // the clock was wrong
		if err = p.Try(ctx, b); err != nil {
			err = fmt.Errorf("the backup %s was tried out and cannot be restored. The last one that could be stays: %w", b.name, err)
		} else if err = p.Owner.Inside(ctx, p.Owner.Name(), func(q *gen.Queries) error { return q.NoteTrial(ctx, now) }); err == nil {
			last = &now
			how := "opened"
			if b.Key != "" { // only the owner of the private key can
				how = "not opened, because they are encrypted: only compared with their checksums"
			}
			p.Log.Info("the backup was tried out", "name", b.name, "files", how)
		}
	}
	if fault := p.removeOld(now, last, days, months); fault != nil {
		err = errors.Join(err, fmt.Errorf("the backup %s is complete, but old ones could not be removed: %w", b.name, fault))
	}
	return err
}

// removeHalves removes what killed runs have left. Nobody is writing it, because only one Owner is open. It goes before
// the new backup, which may need the space.
func (p Place) removeHalves(ctx context.Context) error {
	var faults []error
	if database, err := p.Owner.Beside("restoring"); err == nil { // a longer name was never made
		faults = append(faults, p.drop(ctx, database))
	}
	root, err := p.open()
	if err != nil {
		return errors.Join(append(faults, err)...)
	}
	defer root.Close()
	all, err := list(root)
	faults = append(faults, err)
	for _, b := range all {
		if errors.Is(b.fault, errNoManifest) {
			faults = append(faults, root.RemoveAll(b.name))
		}
	}
	return errors.Join(faults...)
}

// MakeAndNote is Make, and writes time and size into the database, where the administrator sees them.
func (p Place) MakeAndNote(ctx context.Context, now time.Time) (Backup, error) {
	b, err := p.Make(ctx, now)
	if err != nil {
		return b, err
	}
	p.Log.Info("backup", "name", b.name, "bytes", b.bytes(), "files", len(b.Files), "missing", len(b.Missing))
	return b, p.Owner.Inside(ctx, p.Owner.Name(), func(q *gen.Queries) error {
		if err := q.AddInstallation(ctx); err != nil { // the server may not have made the row yet
			return err
		}
		if err := q.NoteBackup(ctx, gen.NoteBackupParams{MadeAt: b.at, Bytes: b.bytes()}); err != nil || b.Schema < 8 {
			return err
		}
		return q.NoteMissing(ctx, int32(len(b.Missing))) // #nosec G115 -- far fewer than 2 billion files
	})
}

// removeOld removes backups that are older than wanted or not complete, and files that no backup names any more.
// lastTrial is when one was last restored for trial, or nil.
func (p Place) removeOld(now time.Time, lastTrial *time.Time, days, months int) error {
	root, err := p.open()
	if err != nil {
		return err
	}
	defer root.Close()
	all, err := list(root)
	if err != nil {
		return err
	}
	wanted, named := keep(all, now, lastTrial, days, months), map[string]bool{}
	for _, b := range all {
		switch {
		case wanted[b.name]:
			for _, file := range b.Files {
				named[file.Path] = true
			}
		case b.fault != nil && !errors.Is(b.fault, errNoManifest):
			// Nobody knows which files it names, so none is removed.
			return fmt.Errorf("the manifest of %s cannot be read: %w. Look at the disk, and remove this folder if it is of no use", b.name, b.fault)
		}
	}
	for _, b := range all {
		if !wanted[b.name] {
			// The manifest goes first: a kill in between leaves a backup that is not complete, and does not look so.
			if err := root.RemoveAll(path.Join(b.name, manifestName)); err != nil {
				return err
			}
			if err := root.RemoveAll(b.name); err != nil {
				return err
			}
		}
	}
	return fs.WalkDir(root.FS(), "files", func(name string, entry fs.DirEntry, err error) error {
		if errors.Is(err, fs.ErrNotExist) && name == "files" {
			return nil
		}
		if err != nil || entry.IsDir() || named[name] {
			return err
		}
		return root.Remove(name)
	})
}

// keep chooses the newest backup of each of the last days and months that have one. All of the last 24 hours stay too,
// and so does the one before an update, even if another one follows on the same day. One that lies in the future stays
// until its time comes, and takes the place of none. However old they are, the last one that was restored for trial stays,
// and for each file that the newest is without, the newest one that has it.
func keep(all []Backup, now time.Time, lastTrial *time.Time, days, months int) map[string]bool {
	wanted, seenDays, seenMonths, seen := map[string]bool{}, map[string]bool{}, map[string]bool{}, map[string]bool{}
	var usable []Backup
	for _, b := range all { // the newest first
		if b.fault != nil {
			continue
		}
		if b.ahead(now) {
			wanted[b.name] = true
			continue
		}
		usable = append(usable, b)
		date := b.at.Local().Format(time.DateOnly)
		month := date[:7]
		update := fmt.Sprint(date, " ", b.Schema)
		if len(seenDays) < days {
			seenDays[date] = true
		}
		if seenDays[date] && !seen[update] || !seenMonths[month] && len(seenMonths) < months || now.Sub(b.at) < day {
			wanted[b.name] = true
		}
		seen[update] = true
		if len(seenMonths) < months {
			seenMonths[month] = true
		}
	}
	first := func(fits func(Backup) bool) {
		if i := slices.IndexFunc(usable, fits); i >= 0 {
			wanted[usable[i].name] = true
		}
	}
	if lastTrial != nil && !lastTrial.After(now.Add(tolerance)) {
		first(func(b Backup) bool { return !b.at.After(*lastTrial) })
	}
	if len(usable) > 0 {
		for _, lost := range usable[0].Missing {
			first(func(b Backup) bool { _, has := b.Files[lost]; return has })
		}
	}
	return wanted
}

// ParseEvery reads the time between two backups. It must divide a day, so that they come at the same times every day.
func ParseEvery(text string) (time.Duration, error) {
	every, err := time.ParseDuration(text)
	if err != nil || every < time.Hour || day%every != 0 {
		return 0, errors.New("--every: wrong value. Expected: 24h, 12h, 8h, 6h, 4h, 3h, 2h or 1h")
	}
	return every, nil
}

// Every calls run at each time of the day that begins at at, until ctx ends. It calls at once if the last time passed
// without a backup, for example because the machine was off.
func Every(ctx context.Context, log *slog.Logger, folder string, every, at time.Duration, run func(context.Context) error) {
	for {
		now := time.Now()
		last, next := times(now, every, at)
		made, ahead, err := Newest(folder, now)
		if ahead != nil {
			log.Warn("backups lie in the future, so the clock was wrong when they were made, or it is wrong now. They do not count. "+
				"If the clock is right, remove these folders", "folder", folder, "backups", ahead)
		}
		if err == nil && made.Before(last) {
			err = run(ctx)
		}
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			log.Error("the backup failed, or something after it; look at the reason. If there is no new backup, the next try is within an hour", "error", err.Error())
			if again := time.Now().Add(time.Hour); again.Before(next) {
				next = again
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(time.Until(next)):
		}
	}
}

// times returns the last time for a backup, which can be now, and the next one, on the clock of this machine.
func times(now time.Time, every, at time.Duration) (last, next time.Time) {
	for t := at - 2*day; ; t += every {
		next = time.Date(now.Year(), now.Month(), now.Day(), 0, int(t/time.Minute), 0, 0, now.Location())
		if next.After(now) {
			return last, next
		}
		last = next
	}
}
