package jobs

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"

	"github.com/KevinPanchal2444/taskpro/server/internal/access"
	"github.com/KevinPanchal2444/taskpro/server/internal/crypto"
	"github.com/KevinPanchal2444/taskpro/server/internal/db"
	"github.com/KevinPanchal2444/taskpro/server/internal/db/gen"
	"github.com/KevinPanchal2444/taskpro/server/internal/mail"
	"github.com/KevinPanchal2444/taskpro/server/internal/webhooks"
)

const triesEnd = 24 * time.Hour // after the job was queued, if the link in the mail does not end sooner

// outcome is the place in the metadata of a job where MailState reads that its end says nothing about the mail server.
const outcome = "outcome"

// The links that belong to a row of auth.email_tokens. The purpose of the row keeps the two mails about an address apart.
var tokens = map[mail.Kind]struct {
	row string
	key crypto.Purpose
}{
	mail.ResetPassword:   {"reset_password", crypto.LinkReset},
	mail.ConfirmAddress:  {"change_email", crypto.LinkEmail},
	mail.AddressChanging: {"stop_email_change", crypto.LinkEmailStop},
}

// sendMail builds and sends one mail. If the server dies after the mail server took the mail and before that is
// written down, the mail goes out again. Both copies have the same Message-ID, so that mail programs can see it.
type sendMail struct {
	river.WorkerDefaults[mail.Job]
	database  *db.DB
	sender    *mail.Sender // nil: there is no mail server
	secretKey []byte
}

func (w *sendMail) Work(ctx context.Context, job *river.Job[mail.Job]) error {
	if w.sender == nil {
		// Waiting would be no better: a mail about something that somebody did hours ago only surprises.
		return fault{"there is no mail server: set TASKPRO_SMTP_URL", true}
	}
	m, linkEnds, err := w.load(ctx, job.Args)
	if errors.Is(err, pgx.ErrNoRows) {
		err = notNeeded("missing")
	}
	if reason, ok := errors.AsType[notNeeded](err); ok {
		if err := river.MetadataSet(ctx, outcome, "not needed"); err != nil {
			return err
		}
		return reason
	}
	if err == nil {
		// An invitation that is sent again is a new mail about the same row, so the number of the job belongs to it.
		m.ID = fmt.Sprintf("%s.%d", job.Args.ID, job.ID)
		if err = w.sender.Send(ctx, m); err == nil {
			return nil
		}
		if errors.Is(err, mail.ErrRecipient) {
			if err := river.MetadataSet(ctx, outcome, "refused"); err != nil {
				return err
			}
		}
		err = fault{err.Error(), errors.Is(err, mail.ErrNever)} // the sender's errors contain no address and no link
	}
	f, known := errors.AsType[fault](err)
	if !known {
		f = fault{text: cause(err)}
	}
	f.final = f.final || lastTry(time.Now(), job.CreatedAt, linkEnds, job.Attempt)
	return f
}

// lastTry tells whether the next try would come too late. linkEnds is zero for a mail without a secret link.
func lastTry(now, queued, linkEnds time.Time, attempt int) bool {
	end := queued.Add(triesEnd)
	if !linkEnds.IsZero() && linkEnds.Before(end) {
		end = linkEnds
	}
	return now.Add(pause(attempt)).After(end)
}

// load finds everything for the mail and signs its link. Its transaction ends before anybody talks to the mail server.
// It returns notNeeded if the mail is not needed any more, and pgx.ErrNoRows if there is nothing with this id.
func (w *sendMail) load(ctx context.Context, job mail.Job) (m mail.Mail, linkEnds time.Time, err error) {
	m.Kind = job.Mail
	var key crypto.Purpose
	err = w.database.Work(ctx, func(tx *db.Tx) error {
		switch job.Mail {
		case mail.ResetPassword, mail.ConfirmAddress, mail.AddressChanging:
			token := tokens[job.Mail]
			row, err := tx.MailForToken(ctx, gen.MailForTokenParams{ID: job.ID, Purpose: token.row})
			key, linkEnds, m.To, m.Language = token.key, row.ExpiresAt, row.Email, row.Locale
			if err == nil && job.Mail == mail.ConfirmAddress {
				m.To = *row.NewEmail // the table wants one for this purpose
			}
			return needed(row.NotNeeded, err)
		case mail.Invitation, mail.ProjectInvitation:
			row, err := tx.MailForInvitation(ctx, job.ID)
			key, linkEnds, m.To, m.Language = crypto.LinkInvite, row.ExpiresAt, row.Email, row.Locale
			m.Person, m.Workspace, m.Project = row.Person, row.Workspace, row.Project
			return needed(row.NotNeeded, err)
		case mail.PasswordStopped, mail.ProviderConnected, mail.SecondStepOn, mail.SecondStepOff, mail.Test, mail.BackupOld, mail.CertificateEnds, mail.SpaceLow:
			row, err := tx.MailForUser(ctx, job.ID)
			m.To, m.Language = row.Email, row.Locale
			return needed(row.NotNeeded, err)
		case mail.OwnerNamed:
			row, err := tx.MailForNewOwner(ctx, gen.MailForNewOwnerParams{ID: job.ID, Workspace: job.Workspace, Owner: job.Owner})
			m.To, m.Language, m.Person, m.Workspace, m.Slug = row.Email, row.Locale, row.Person, row.Workspace, row.Slug
			return needed(row.NotNeeded, err)
		case mail.WebhookOff:
			row, err := tx.MailForWebhook(ctx, job.ID)
			m.To, m.Language, m.Workspace, m.Slug = row.Email, row.Locale, row.Workspace, row.Slug
			if row.ProjectKey != "" {
				m.Slug += "/p/" + row.ProjectKey
			}
			if u, err := url.Parse(row.Url); err == nil {
				m.Receiver = u.Host
			}
			if err = needed(row.NotNeeded, err); err != nil {
				return err
			}
			if err := tx.ActAs(ctx, gen.ActAsParams{UserID: row.CreatedBy, WorkspaceID: row.WorkspaceID}); err != nil {
				return err
			}
			if err = webhooks.May(ctx, tx, row.ProjectID); errors.Is(err, access.ErrHidden) || errors.Is(err, access.ErrForbidden) {
				return notNeeded("looks after it no longer")
			}
			return err
		case mail.Unread:
			row, err := tx.MailForNews(ctx, job.ID)
			if err = needed(row.NotNeeded, err); err != nil {
				return err
			}
			m.To, m.Language, m.Workspace, m.Slug = row.Email, row.Locale, row.Workspace, row.Slug
			m.News, m.More, err = newsOf(ctx, tx, row)
			return err
		}
		return fault{"unknown kind of mail", true}
	})
	if err == nil && key != "" {
		m.Token, err = crypto.SignLink(w.secretKey, key, job.ID)
	}
	return m, linkEnds, err
}

func needed(reason string, err error) error {
	if err == nil && reason != "" {
		return notNeeded(reason)
	}
	return err
}

// MailState says how sending goes, for the administrator.
type MailState struct {
	Server      bool // false: there is no mail server
	Waiting     int64
	Failed      int64     // for good, in the last 7 days
	LastFault   string    // of the mail server or this one, not of a single recipient
	LastFaultAt time.Time // zero: none in the last 7 days
	LastDone    time.Time // the newest mail that went out; zero: none in the last 7 days
}

// Works tells whether mails go out, as far as the last job shows.
func (s MailState) Works() bool { return s.Server && !s.LastFaultAt.After(s.LastDone) }

// Cancelled is what River writes before the reason of a job that ends for good.
const Cancelled = "JobCancelError: "

func ReadMailState(ctx context.Context, database *db.DB, sender *mail.Sender) (state MailState, err error) {
	err = database.Work(ctx, func(tx *db.Tx) error {
		row, err := tx.MailState(ctx)
		state = MailState{sender != nil, row.Waiting, row.Failed, strings.TrimPrefix(row.LastFault, Cancelled), row.LastFaultAt.Time, row.LastDone.Time}
		return err
	})
	return state, err
}
