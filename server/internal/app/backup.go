package app

import (
	"context"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"time"

	"github.com/KevinPanchal2444/taskpro/server/internal/backup"
	"github.com/KevinPanchal2444/taskpro/server/internal/db"
)

// Where the image has them. Tests use others.
var backupFolder, filesFolder = "/backup", "/data/files"

// asOwner is for the commands that work with the rights of the owner of the tables. Only one of them runs at a time.
func asOwner(ctx context.Context, settings Settings, log *slog.Logger, do func(backup.Place) error) error {
	owner, err := db.OpenOwner(ctx, settings.DBOwner.Reveal(), func() {
		log.Info("waiting, because another migrate, backup or restore is running")
	})
	if err != nil {
		return err
	}
	defer owner.Close()
	return do(backup.Place{Owner: owner, Folder: backupFolder, Files: filesFolder, PublicKey: settings.BackupKey, Version: Version(), Log: log})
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
		return p.Restore(ctx, time.Now(), name, replace, in, out)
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
