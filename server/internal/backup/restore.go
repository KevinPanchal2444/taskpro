package backup

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/KevinPanchal2444/taskpro/server/internal/crypto"
	"github.com/KevinPanchal2444/taskpro/server/internal/db"
	"github.com/KevinPanchal2444/taskpro/server/internal/db/gen"
	"github.com/KevinPanchal2444/taskpro/server/internal/storage"
)

// Try loads a backup into an empty database beside the real one, compares it with its manifest, and removes it again.
func (p Place) Try(ctx context.Context, b Backup) error {
	root, err := p.open()
	if err != nil {
		return err
	}
	defer root.Close()
	if err := b.check(ctx, root); err != nil {
		return err
	}
	database, _, err := p.load(ctx, root, b, b.key, "trial")
	if err != nil {
		return err
	}
	return p.drop(ctx, database)
}

// drop works also when the command was stopped.
func (p Place) drop(ctx context.Context, database string) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	return p.Owner.Drop(ctx, database)
}

// check compares everything that the backup names with its checksum. It names all faults at once.
func (b Backup) check(ctx context.Context, root *os.Root) error {
	var faults []error
	files := slices.SortedFunc(maps.Values(b.Files), func(x, y stored) int { return strings.Compare(x.Path, y.Path) })
	for _, file := range append([]stored{b.Dump}, files...) {
		if err := ctx.Err(); err != nil {
			return err
		}
		in, err := root.Open(file.Path)
		if errors.Is(err, fs.ErrNotExist) {
			faults = append(faults, fmt.Errorf("%s is missing", file.Path))
			continue
		}
		sum := sha256.New()
		if err == nil {
			_, err = io.Copy(sum, in)
			_ = in.Close()
		}
		if err != nil {
			faults = append(faults, fmt.Errorf("%s cannot be read: %w", file.Path, err))
		} else if hex.EncodeToString(sum.Sum(nil)) != file.SHA256 {
			faults = append(faults, fmt.Errorf("%s is damaged or was changed", file.Path))
		}
	}
	if faults == nil {
		return nil
	}
	return fmt.Errorf("%w\nIn the second place there may be a good copy. If a damaged file is removed from the folder files, the next backup copies it from the server again", errors.Join(faults...))
}

// load puts the dump into a new database beside the real one. After a fault nothing of it is left.
func (p Place) load(ctx context.Context, root *os.Root, b Backup, key *crypto.BackupKey, suffix string) (_ string, files []gen.StoredFilesRow, err error) {
	database, err := p.Owner.Beside(suffix)
	if err != nil {
		return "", nil, err
	}
	in, err := b.read(root, b.Dump, key)
	if err != nil {
		return "", nil, err
	}
	defer in.Close()
	defer func() {
		if err != nil {
			err = errors.Join(err, p.drop(ctx, database))
		}
	}()
	if err := p.Owner.Create(ctx, database); err != nil {
		return "", nil, err
	}
	if err := p.tool(ctx, "pg_restore", database, in, io.Discard, "--exit-on-error", "--single-transaction", "--no-owner"); err != nil {
		return "", nil, fmt.Errorf("the dump cannot be loaded: %w", err)
	}
	err = p.Owner.Look(ctx, database, func(m db.Moment) error {
		files = m.Files
		if maps.Equal(m.Rows, b.Rows) {
			return nil
		}
		var other []string
		for table := range maps.Keys(b.Rows) {
			if m.Rows[table] != b.Rows[table] {
				other = append(other, fmt.Sprintf("%s has %d rows instead of %d", table, m.Rows[table], b.Rows[table]))
			}
		}
		slices.Sort(other)
		return fmt.Errorf("the database from the dump is not the one in the manifest: %s", strings.Join(other, ", "))
	})
	return database, files, err
}

// Restore puts a backup in the place of the database. which is its name or "latest". in gives the private key, if the
// backup is encrypted. A database that is not empty stays under another name, and only with replace.
func (p Place) Restore(ctx context.Context, now time.Time, which string, replace bool, in io.Reader, out io.Writer) error {
	root, err := p.open()
	if err != nil {
		return err
	}
	defer root.Close()
	b, err := choose(root, now, which)
	if err != nil {
		return err
	}
	known, err := db.Newest(db.Migrations())
	if err != nil {
		return err
	}
	if b.Schema > known {
		return fmt.Errorf("the backup %s was made by Taskpro %s, whose database has version %d. This is Taskpro %s, which knows only %d: use that version or a newer one", b.name, b.Version, b.Schema, p.Version, known)
	}
	if p.Files == "" && len(b.Files) > 0 {
		return fmt.Errorf("the backup %s contains files, and this server keeps them in an S3 storage, so nothing was changed. Take TASKPRO_FILES=s3 out of taskpro.env, restore, and then copy the files into the bucket as the guide says", b.name)
	}
	var filled, changed bool // changed: the secret key, after the backup was made
	if err := p.Owner.Look(ctx, p.Owner.Name(), func(m db.Moment) error { filled, changed = len(m.Rows) > 0, m.Rows["auth.retired_keys"] > 0; return nil }); err != nil {
		return err
	}
	if changed {
		if err := p.Owner.Inside(ctx, p.Owner.Name(), func(q *gen.Queries) (err error) { changed, err = q.KeyChangedAfter(ctx, b.At); return err }); err != nil {
			return err
		}
	}
	if filled {
		if !replace {
			return fmt.Errorf("the database %s is not empty, so nothing was changed. With --replace the backup takes its place, and the database of now stays under another name", p.Owner.Name())
		}
		if n, err := p.Owner.Users(ctx); err != nil || n > 0 {
			return errors.Join(err, fmt.Errorf("the database has %d connections, so nothing was changed. Stop everything that uses it: docker compose stop server backup", n))
		}
	}
	if err := b.check(ctx, root); err != nil {
		return fmt.Errorf("the backup %s cannot be restored, nothing was changed: %w", b.name, err)
	}
	var key *crypto.BackupKey
	if b.Key != "" {
		_, _ = fmt.Fprintf(out, "The backup is encrypted. Expected on the standard input: the private key that belongs to %s\n", short(b.Key))
		if key, err = crypto.ReadBackupKey(in); err != nil {
			return fmt.Errorf("%w. Nothing was changed. Give the file with the key like this: docker compose run --rm -T migrate restore %s < key.txt", err, which)
		}
		if key.Public() != b.Key {
			return fmt.Errorf("this private key belongs to %s, the backup needs the one that belongs to %s. Nothing was changed", short(key.Public()), short(b.Key))
		}
	}

	database, files, err := p.load(ctx, root, b, key, "restoring")
	if err != nil {
		return fmt.Errorf("the backup %s cannot be restored, the database was not changed: %w", b.name, err)
	}
	old, err := p.Owner.Beside("before_" + now.UTC().Format("20060102t150405"))
	var tokens []gen.WorkingTokensRow
	if err == nil {
		err = p.restoreFiles(ctx, root, b, key, files)
	}
	if err == nil {
		err = db.Migrate(ctx, p.Owner.Address(database), db.Migrations())
	}
	if err == nil {
		tokens, err = p.putInOrder(ctx, database, b)
	}
	if err == nil {
		err = p.Owner.Replace(ctx, database, old)
	}
	if err != nil {
		return errors.Join(fmt.Errorf("the restore failed, the database was not changed: %w", err), p.drop(ctx, database))
	}

	_, _ = fmt.Fprintf(out, "Restored: %s, made by Taskpro %s, with %d files.\nEverybody has to sign in again. Mails and jobs that were waiting are dropped.\n", b.name, b.Version, len(b.Files))
	if changed {
		_, _ = fmt.Fprintln(out, "The secret key was changed after this backup was made, so the backup needs the key from before. Put that one behind TASKPRO_SECRET_KEY= in taskpro.env before you start anything. Otherwise second steps, providers and webhooks do not work.")
	}
	if b.InS3 && p.Files != "" {
		_, _ = fmt.Fprintln(out, "The files are not in this backup, because they were in an S3 storage. Set TASKPRO_FILES=s3 again, or copy them out of the bucket as the guide says.")
	}
	for _, lost := range b.Missing {
		_, _ = fmt.Fprintf(out, "The file %s could not be read on the server already when the backup was made.\n", lost)
	}
	if len(tokens) > 0 {
		_, _ = fmt.Fprintln(out, "These API tokens work. Those that were revoked after the backup must be revoked again:")
		for _, t := range tokens {
			_, _ = fmt.Fprintf(out, "  %s, workspace %s: %q, made on %s\n", t.Email, t.Workspace, t.Name, t.CreatedAt.Format(time.DateOnly))
		}
	}
	if filled {
		_, _ = fmt.Fprintf(out, "The database of before is still there. When all is well, remove it: docker compose exec db dropdb -U taskpro_owner %s\n", old)
	} else if err := p.drop(ctx, old); err != nil {
		return fmt.Errorf("the restore is complete, but the empty database %s could not be removed: %w", old, err)
	}
	_, err = fmt.Fprintln(out, "Now start everything: docker compose up -d")
	return err
}

// short is enough of a public key to find it; the whole has 1959 letters.
func short(key string) string { return key[:min(len(key), 20)] + "…" }

// choose finds the backup with this name, or the newest complete one. If that lies in the future, a clock was wrong and
// nobody knows which one is the newest, so the administrator must name one.
func choose(root *os.Root, now time.Time, which string) (Backup, error) {
	all, err := list(root)
	if err != nil {
		return Backup{}, err
	}
	if made := slices.DeleteFunc(slices.Clone(all), func(b Backup) bool { return b.fault != nil }); which == "latest" && len(made) > 0 {
		if !made[0].ahead(now) {
			return made[0], nil
		}
		usual := "There is no other one"
		if i := slices.IndexFunc(made, func(b Backup) bool { return !b.ahead(now) }); i > 0 {
			usual = "The newest one before now is " + made[i].name
		}
		return Backup{}, fmt.Errorf("the newest backup, %s, lies in the future: the clock was wrong when it was made, or it is wrong now. Nothing was changed. "+
			"%s. Give the name of the one that you want instead of latest", made[0].name, usual)
	}
	var complete []string
	for _, b := range all {
		if b.name == which && b.fault == nil {
			return b, nil
		}
		if b.name == which {
			err = fmt.Errorf("the backup %s cannot be used: %w", which, b.fault)
		}
		if b.fault == nil {
			complete = append(complete, b.name)
		}
	}
	if err == nil {
		err = fmt.Errorf("there is no backup %s", which)
	}
	if complete == nil {
		return Backup{}, fmt.Errorf("%w. The folder has no complete backup", err)
	}
	return Backup{}, fmt.Errorf("%w. Complete are: %s", err, strings.Join(complete, ", "))
}

// restoreFiles gives the server the files that it does not have. It removes none; the nightly cleaning does that.
func (p Place) restoreFiles(ctx context.Context, root *os.Root, b Backup, key *crypto.BackupKey, files []gen.StoredFilesRow) error {
	if len(b.Files) == 0 {
		return nil
	}
	server, err := os.OpenRoot(p.Files)
	if err != nil {
		return fmt.Errorf("the folder for the server's files cannot be used: %w", err)
	}
	defer server.Close()
	for _, file := range files {
		if err := ctx.Err(); err != nil {
			return err
		}
		from, ok := b.Files[file.StorageKey]
		if !ok { // the server had lost it, see Missing
			continue
		}
		to, err := storage.Place(file.StorageKey)
		if err != nil {
			return err
		}
		if there, err := server.Open(to); err == nil {
			err = copySame(io.Discard, there, file.Sha256)
			_ = there.Close()
			if err == nil {
				continue
			}
		}
		if err := server.MkdirAll(path.Dir(to), 0o700); err != nil {
			return err
		}
		in, err := b.read(root, from, key)
		if err != nil {
			return err
		}
		_, err = store(server, to, nil, func(out io.Writer) error { return copySame(out, in, file.Sha256) })
		_ = in.Close()
		if err != nil {
			return fmt.Errorf("%s: %w", from.Path, err)
		}
	}
	return nil
}

// putInOrder takes away what would cause damage in a database that has gone back in time.
func (p Place) putInOrder(ctx context.Context, database string, b Backup) (tokens []gen.WorkingTokensRow, err error) {
	err = p.Owner.Inside(ctx, database, func(q *gen.Queries) error {
		for _, do := range []func(context.Context) error{q.RenewEpoch, q.EndAllSessions, q.DropWaitingJobs, q.RemakeThumbnails, q.ForgetNotesOfLost, q.DropWaitingDeliveries, q.SilenceNotifications} {
			if err := do(ctx); err != nil {
				return err
			}
		}
		if err := q.NoteRestore(ctx, b.name); err != nil {
			return err
		}
		// The dump was made before the note about it.
		if err := q.NoteBackup(ctx, gen.NoteBackupParams{MadeAt: b.at, Bytes: b.bytes()}); err != nil {
			return err
		}
		tokens, err = q.WorkingTokens(ctx)
		return err
	})
	return tokens, err
}
