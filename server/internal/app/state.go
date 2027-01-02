package app

import (
	"context"
	"crypto/x509"
	"errors"
	"io/fs"
	"net/url"
	"strings"
	"time"

	"github.com/KevinPanchal2444/taskpro/server/internal/db"
	"github.com/KevinPanchal2444/taskpro/server/internal/http"
	"github.com/KevinPanchal2444/taskpro/server/internal/jobs"
	"github.com/KevinPanchal2444/taskpro/server/internal/mail"
	"github.com/KevinPanchal2444/taskpro/server/internal/storage"
)

// What is wrong with a part of the installation, in one word. `taskpro doctor`, the page about the state and the mails to
// the administrators make their own sentences of it.

func spaceProblem(free, size uint64) string {
	switch {
	case free < leastRoom: // the server then takes no more files
		return "full"
	case float64(free) < 0.15*float64(size): // the same limit as in deploy/alerts
		return "low"
	}
	return ""
}

// certificateProblem is not for an installation in which something else encrypts.
func certificateProblem(settings Settings, name string) (certificate *x509.Certificate, problem string, err error) {
	certificate, err = readCertificate(settings)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return nil, "none", err
	case err != nil:
		return nil, "unreadable", err
	case time.Until(certificate.NotAfter) <= 0:
		return certificate, "ended", nil
	case time.Now().Before(certificate.NotBefore):
		return certificate, "not_yet", nil
	case certificate.VerifyHostname(name) != nil:
		return certificate, "other_name", nil
	case time.Until(certificate.NotAfter) < renewBefore:
		return certificate, "soon", nil
	}
	return certificate, "", nil
}

func (last backupNote) problem() string {
	tried := last.setupAt // the first backup is about as old as the set-up
	if !last.tried.IsZero() && time.Since(last.tried) > -tolerance {
		tried = last.tried
	}
	switch age := time.Since(last.at); {
	case last.at.IsZero() && last.setupAt.IsZero():
		return "not_yet"
	case last.at.IsZero():
		return "none"
	case age < -tolerance:
		return "future"
	case age > oldBackup:
		return "old"
	case !tried.IsZero() && time.Since(tried) > oldTrial:
		return "untried"
	case last.missing > 0:
		return "missing"
	}
	return ""
}

const (
	lateJob   = 5 * time.Minute // as in deploy/alerts
	lookTime  = 5 * time.Second // at a storage that does not answer
	oldToMail = 48 * time.Hour  // a backup; later than the page says it, because a mail should not come for one bad night
)

// statusOf finds out what the page about the state shows. What cannot be found out is a trouble too.
func statusOf(settings Settings, database *db.DB, sender *mail.Sender) func(context.Context) []http.PartState {
	return func(ctx context.Context) []http.PartState {
		return []http.PartState{databaseStatus(ctx, database), mailStatus(ctx, database, sender), storageStatus(ctx, settings),
			jobsStatus(ctx, database), backupStatus(ctx, database), certificateStatus(settings)}
	}
}

// judged gives an item its state: ok without a problem, warn for those that are named, and wrong for all others.
func judged(item http.PartState, warnings string) http.PartState {
	switch {
	case item.Problem == "":
		item.State = "ok"
	case strings.Contains(" "+warnings+" ", " "+item.Problem+" "):
		item.State = "warn"
	default:
		item.State = "wrong"
	}
	return item
}

func databaseStatus(ctx context.Context, database *db.DB) http.PartState {
	item := http.PartState{What: "database"}
	about, err := aboutDatabase(ctx, database)
	if err != nil {
		item.Problem, item.Detail = "unreadable", oneLine(err)
	} else {
		item.Detail, _, _ = strings.Cut(about.Version, " ")
	}
	return judged(item, "")
}

func mailStatus(ctx context.Context, database *db.DB, sender *mail.Sender) http.PartState {
	item := http.PartState{What: "mail"}
	state, err := jobs.ReadMailState(ctx, database, sender)
	switch {
	case err != nil:
		item.Problem, item.Detail = "unreadable", oneLine(err)
	case !state.Server:
		item.Problem = "none"
	case !state.Works():
		item.Problem, item.Detail, item.At = "failing", state.LastFault, moment(state.LastFaultAt)
	default:
		item.At = moment(state.LastDone)
	}
	item.Count = state.Waiting
	return judged(item, "none")
}

func storageStatus(ctx context.Context, settings Settings) http.PartState {
	item := http.PartState{What: "storage"}
	free, size, err := storage.Space(filesFolder)
	item.Bytes, item.Of = int64(free), int64(size) // #nosec G115 -- no disk is that large
	item.Problem = spaceProblem(free, size)
	if err == nil && withS3(settings) { // the folder holds every upload first
		ctx, cancel := context.WithTimeout(ctx, lookTime)
		defer cancel()
		s3, fault := bucket(settings)
		if fault == nil {
			_, fault = s3.Try(ctx)
		}
		err = fault
	}
	if err != nil {
		item.Problem, item.Detail = "unreadable", oneLine(err)
	}
	return judged(item, "low")
}

func jobsStatus(ctx context.Context, database *db.DB) http.PartState {
	item := http.PartState{What: "jobs"}
	var late bool
	var failed int64
	err := database.Work(ctx, func(tx *db.Tx) error {
		queues, err := tx.QueueState(ctx)
		if err != nil {
			return err
		}
		for _, q := range queues {
			item.Count += q.Waiting
			// Imports and exports may take hours, and others then wait behind them.
			late = late || q.Queue != "slow" && q.OldestSeconds > lateJob.Seconds()
		}
		failed, err = tx.JobsFailed(ctx)
		return err
	})
	switch {
	case err != nil:
		item.Problem, item.Detail = "unreadable", oneLine(err)
	case late:
		item.Problem = "late"
	case failed > 0:
		item.Problem, item.Count = "failed", failed
	}
	return judged(item, "failed")
}

func backupStatus(ctx context.Context, database *db.DB) http.PartState {
	item := http.PartState{What: "backup"}
	last, err := lastBackup(ctx, database)
	if err != nil {
		item.Problem, item.Detail = "unreadable", oneLine(err)
	} else {
		item.Problem, item.At, item.Bytes, item.Count = last.problem(), moment(last.at), last.bytes, int64(last.missing)
	}
	return judged(item, "not_yet untried missing")
}

func certificateStatus(settings Settings) http.PartState {
	item := http.PartState{What: "certificate"}
	address, err := url.Parse(settings.URL)
	if settings.TLS == "off" || err != nil {
		return judged(item, "") // without a day: something in front of the server encrypts
	}
	certificate, problem, err := certificateProblem(settings, address.Hostname())
	item.Problem = problem
	if err != nil {
		item.Detail = oneLine(err)
	} else {
		item.At = moment(certificate.NotAfter)
	}
	return judged(item, "soon")
}

func moment(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	return new(t.UTC())
}

// troublesOf finds out what the administrators get a mail about. Without a mail server they get none.
func troublesOf(settings Settings, database *db.DB, sender *mail.Sender) func(context.Context) ([]mail.Kind, error) {
	return func(ctx context.Context) (troubles []mail.Kind, err error) {
		if sender == nil {
			return nil, nil
		}
		last, err := lastBackup(ctx, database)
		if err != nil {
			return nil, err
		}
		if last.at.IsZero() {
			last.at = last.setupAt
		}
		if !last.at.IsZero() && time.Since(last.at) > oldToMail {
			troubles = append(troubles, mail.BackupOld)
		}
		if free, size, err := storage.Space(filesFolder); err == nil && float64(free) < 0.10*float64(size) {
			troubles = append(troubles, mail.SpaceLow)
		}
		if settings.TLS != "off" {
			if certificate, err := readCertificate(settings); err == nil && time.Until(certificate.NotAfter) < renewBefore {
				troubles = append(troubles, mail.CertificateEnds)
			}
		}
		return troubles, nil
	}
}
