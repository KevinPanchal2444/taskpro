package app

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"path/filepath"
	"strings"
	"time"

	"github.com/KevinPanchal2444/taskpro/server/internal/backup"
	"github.com/KevinPanchal2444/taskpro/server/internal/db"
	"github.com/KevinPanchal2444/taskpro/server/internal/secretkey"
	"github.com/KevinPanchal2444/taskpro/server/internal/storage"
)

// Where the image has them. Tests use others.
var backupFolder, filesFolder = "/backup", "/data/files"

// store is where the server keeps the contents of files.
func store(s Settings) (storage.Store, error) {
	if !withS3(s) {
		return storage.NewFolder(filesFolder), nil
	}
	return bucket(s)
}

func bucket(s Settings) (*storage.Bucket, error) {
	return storage.NewBucket(storage.S3{Endpoint: s.S3Endpoint, Bucket: s.S3Bucket, Region: s.S3Region, AccessKey: s.S3AccessKey.Reveal(), SecretKey: s.S3SecretKey.Reveal()},
		filepath.Join(filesFolder, "incoming"))
}

// asOwner is for the commands that work with the rights of the owner of the tables. Only one of them runs at a time.
func asOwner(ctx context.Context, settings Settings, log *slog.Logger, do func(backup.Place) error) error {
	owner, err := db.OpenOwner(ctx, settings.DBOwner.Reveal(), func() {
		log.Info("waiting, because another migrate, backup or restore is running")
	})
	if err != nil {
		return err
	}
	defer owner.Close()
	files := filesFolder
	if withS3(settings) {
		files = ""
	}
	return do(backup.Place{Owner: owner, Folder: backupFolder, Files: files, PublicKey: settings.BackupKey, Version: Version(), Log: log})
}

// Backup makes one backup, or one at a time regularly until ctx ends if every is not empty.
func Backup(ctx context.Context, env []string, every string, out io.Writer) error {
	settings, warnings, err := LoadForOwner(env)
	if err != nil {
		return err
	}
	log := newLog(out, settings, warnings)
	run := func(ctx context.Context) error {
		return asOwner(ctx, settings, log, func(p backup.Place) error {
			return p.Run(ctx, time.Now(), settings.BackupDays, settings.BackupMonths)
		})
	}
	if every == "" {
		return run(ctx)
	}
	between, err := backup.ParseEvery(every)
	if err != nil {
		return err
	}
	backup.Every(ctx, log, backupFolder, between, settings.BackupAt, run)
	return nil
}

// Restore puts the backup with this name in the place of the database, or the latest one.
func Restore(ctx context.Context, env []string, name string, replace bool, in io.Reader, out io.Writer) error {
	settings, warnings, err := LoadForOwner(env)
	if err != nil {
		return err
	}
	return asOwner(ctx, settings, newLog(out, settings, warnings), func(p backup.Place) error {
		if err := p.Restore(ctx, time.Now(), name, replace, in, out); err != nil {
			return err
		}
		opened, all, err := secretkey.Opens(ctx, p.Owner, []byte(settings.SecretKey.Reveal()))
		if err != nil {
			return fmt.Errorf("the restore is complete, but nobody knows whether the secret key fits: %w", err)
		}
		if opened < all {
			_, _ = fmt.Fprintf(out, "The key in TASKPRO_SECRET_KEY opens only %d of the %d stored secrets in this backup. If the server had another key when the backup was made, put that one into taskpro.env first. "+
				"What does not open must be set up again: second steps, providers, webhooks and imports from Jira.\n", opened, all)
		}
		_, err = fmt.Fprintln(out, "Now start everything: docker compose up -d")
		return err
	})
}

// RotateKey gives the installation another secret key, which it reads from in. The old one is in the settings.
func RotateKey(ctx context.Context, env []string, in io.Reader, out io.Writer) error {
	settings, warnings, err := LoadForOwner(env)
	if err != nil {
		return err
	}
	if _, err := fmt.Fprintln(out, "Paste the new secret key and press Enter:"); err != nil {
		return err
	}
	line, err := bufio.NewReader(in).ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return err
	}
	var fresh Settings
	if !setSecretKey(&fresh, strings.TrimSpace(line)) {
		return errors.New("this is not a secret key, so nothing was changed. Expected: " + find("TASKPRO_SECRET_KEY").expected)
	}
	return asOwner(ctx, settings, newLog(out, settings, warnings), func(p backup.Place) error {
		return secretkey.Change(ctx, p.Owner, []byte(settings.SecretKey.Reveal()), []byte(fresh.SecretKey.Reveal()), out)
	})
}

// Migrate brings the database up to date and gives the server's roles their passwords. It runs before each start of
// the server, as the owner of the tables. If there is something to change, it makes a backup first.
func Migrate(ctx context.Context, env []string, out io.Writer) error {
	return migrate(ctx, env, out, db.Migrations())
}

func migrate(ctx context.Context, env []string, out io.Writer, migrations fs.FS) error {
	settings, warnings, err := LoadForOwner(env)
	if err != nil {
		return err
	}
	log := newLog(out, settings, warnings)
	return asOwner(ctx, settings, log, func(p backup.Place) error {
		if at, err := p.Owner.KeyRetired(ctx, []byte(settings.SecretKey.Reveal())); err != nil {
			return err
		} else if at != nil {
			return fmt.Errorf("the secret key in TASKPRO_SECRET_KEY was replaced on %s by `taskpro admin rotate-key`, so nothing was changed: put the new one into taskpro.env", at.Format(time.DateOnly))
		}
		newest, err := db.Newest(migrations)
		if err != nil {
			return err
		}
		version, err := p.Owner.Version(ctx)
		if err != nil {
			return err
		}
		if version > 0 && version < newest {
			if _, err := p.MakeAndNote(ctx, time.Now()); err != nil {
				return fmt.Errorf("the database was not changed, because the backup before it failed: %w", err)
			}
		}
		if err := db.Migrate(ctx, settings.DBOwner.Reveal(), migrations); err != nil {
			return err
		}
		if err := db.SetPasswords(ctx, settings.DBOwner.Reveal(), []byte(settings.SecretKey.Reveal())); err != nil {
			return err
		}
		log.Info("the database is up to date")
		return nil
	})
}
