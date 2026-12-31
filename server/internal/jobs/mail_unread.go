package jobs

import (
	"context"
	"time"

	"github.com/riverqueue/river"

	"github.com/KevinPanchal2444/taskpro/server/internal/db"
	"github.com/KevinPanchal2444/taskpro/server/internal/db/gen"
	"github.com/KevinPanchal2444/taskpro/server/internal/mail"
)

const (
	unreadTime = 10 * time.Minute // until news go out by mail: whoever works in the app has read them by then
	mostNews   = 30               // in one mail
)

// every is each full five minutes, each quarter of an hour and so on, and not some time after the start of the server.
type every time.Duration

func (e every) Next(now time.Time) time.Time {
	return now.Truncate(time.Duration(e)).Add(time.Duration(e))
}

type mailUnread struct{}

func (mailUnread) Kind() string { return "mail_unread" }

// unreadMailer queues one mail for each person and workspace with news that nobody has read. What has gone into a mail is
// marked in the same transaction, so a second run finds nothing.
type unreadMailer struct {
	river.WorkerDefaults[mailUnread]
	database  *db.DB
	hasServer bool // without a mail server news are only marked. Otherwise old ones would go out when there is one
	now       func() time.Time
}

func (w *unreadMailer) Work(ctx context.Context, _ *river.Job[mailUnread]) error {
	now := w.now()
	return w.database.Work(ctx, func(tx *db.Tx) error {
		mails, err := tx.TakeUnread(ctx, gen.TakeUnreadParams{Before: now.Add(-unreadTime), Now: now})
		if err != nil || !w.hasServer {
			return err
		}
		for _, newest := range mails {
			if err := tx.Queue(ctx, mail.Job{Mail: mail.Unread, ID: newest}); err != nil {
				return err
			}
		}
		return nil
	})
}

// newsOf finds what is still worth telling at the moment when the mail goes out.
func newsOf(ctx context.Context, tx *db.Tx, about gen.MailForNewsRow) (news []mail.News, more bool, err error) {
	if err := tx.ActAs(ctx, gen.ActAsParams{UserID: about.UserID, WorkspaceID: about.WorkspaceID}); err != nil {
		return nil, false, err
	}
	rows, err := tx.News(ctx, gen.NewsParams{Workspace: about.WorkspaceID, Person: about.UserID, At: about.EmailedAt, Most: mostNews + 1})
	if err != nil {
		return nil, false, err
	}
	if len(rows) == 0 {
		return nil, false, notNeeded("read")
	}
	for _, r := range rows[:min(len(rows), mostNews)] {
		n := mail.News{What: r.Kind, Key: r.Key, Count: int(r.Tasks), Person: r.Person, Title: r.Title, Project: r.Project, Status: r.Status, Quote: r.Quote}
		if r.Kind == "assigned" && r.Key == "" {
			n.What = "assigned_many"
		}
		news = append(news, n)
	}
	return news, len(rows) > mostNews, nil
}
