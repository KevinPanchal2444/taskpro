package jobs

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"

	"github.com/KevinPanchal2444/taskpro/server/internal/crypto"
	"github.com/KevinPanchal2444/taskpro/server/internal/db"
	"github.com/KevinPanchal2444/taskpro/server/internal/db/gen"
	"github.com/KevinPanchal2444/taskpro/server/internal/mail"
)

const triesEnd = 24 * time.Hour // after the job was queued, if the link in the mail does not end sooner

// The links that belong to a row of auth.email_tokens. The purpose of the row keeps the two mails about an address apart.
var tokens = map[mail.Kind]struct {
	row string
	key crypto.Purpose
}{
	mail.ResetPassword:   {"reset_password", crypto.LinkReset},
	mail.ConfirmAddress:  {"change_email", crypto.LinkEmail},
	mail.AddressChanging: {"stop_email_change", crypto.LinkEmail},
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
		return nil // used, ended, cancelled or deleted since then: nobody needs this mail any more
	}
	if err == nil {
		// An invitation that is sent again is a new mail about the same row, so the number of the job belongs to it.
		m.ID = fmt.Sprintf("%s.%d", job.Args.ID, job.ID)
		if err = w.sender.Send(ctx, m); err == nil {
			return nil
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
// It returns pgx.ErrNoRows if the mail is not needed any more.
func (w *sendMail) load(ctx context.Context, job mail.Job) (m mail.Mail, linkEnds time.Time, err error) {
	m.Kind = job.Mail
	var key crypto.Purpose
	err = w.database.Work(ctx, func(tx *db.Tx) error {
		switch job.Mail {
		case mail.ResetPassword, mail.ConfirmAddress, mail.AddressChanging:
			token := tokens[job.Mail]
			row, err := tx.MailForToken(ctx, gen.MailForTokenParams{ID: job.ID, Purpose: token.row})
			key, linkEnds, m.To, m.Language = token.key, row.ExpiresAt.Time, row.Email, row.Locale
			if job.Mail == mail.ConfirmAddress {
				m.To = row.NewEmail.String
			}
			return err
		case mail.Invitation, mail.ProjectInvitation:
			row, err := tx.MailForInvitation(ctx, job.ID)
			key, linkEnds, m.To, m.Language = crypto.LinkInvite, row.ExpiresAt.Time, row.Email, row.Locale
			m.Person, m.Workspace, m.Project = row.Person, row.Workspace, row.Project
			return err
		case mail.PasswordStopped, mail.Test:
			row, err := tx.MailForUser(ctx, job.ID)
			m.To, m.Language = row.Email, row.Locale
			return err
		}
		return fault{"unknown kind of mail", true}
	})
	if err == nil && key != "" {
		m.Token, err = crypto.SignLink(w.secretKey, key, job.ID)
	}
	return m, linkEnds, err
}

// MailState says how sending goes, for the administrator.
type MailState struct {
	Server      bool // false: there is no mail server
	Waiting     int64
	Failed      int64 // for good, in the last 7 days
	LastFault   string
	LastFaultAt time.Time // zero: none in the last 7 days
	LastDone    time.Time // the newest job without a fault; zero: none in the last 24 hours
}

// Works tells whether mails go out, as far as the last job shows.
func (s MailState) Works() bool { return s.Server && !s.LastFaultAt.After(s.LastDone) }

func ReadMailState(ctx context.Context, database *db.DB, sender *mail.Sender) (state MailState, err error) {
	err = database.Work(ctx, func(tx *db.Tx) error {
		row, err := tx.MailState(ctx)
		state = MailState{sender != nil, row.Waiting, row.Failed, row.LastFault, row.LastFaultAt.Time, row.LastDone.Time}
		return err
	})
	return state, err
}
