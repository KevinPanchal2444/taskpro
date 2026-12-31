package jobs

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/riverqueue/river"

	"github.com/KevinPanchal2444/taskpro/server/internal/db"
	"github.com/KevinPanchal2444/taskpro/server/internal/db/gen"
	"github.com/KevinPanchal2444/taskpro/server/internal/feed"
)

// Reminders come at eight in the morning where the person lives. If the server was off then, they still come before noon.
const remindFrom, remindUntil = 8, 12

type dueReminders struct{}

func (dueReminders) Kind() string { return "due_reminders" }

// reminder writes into the inboxes what is due tomorrow or overdue. Each reminder has a key of its own, so none comes twice.
type reminder struct {
	river.WorkerDefaults[dueReminders]
	database *db.DB
	now      func() time.Time
}

func (w *reminder) Work(ctx context.Context, _ *river.Job[dueReminders]) error {
	now := w.now()
	var all []gen.RemindersRow
	if err := w.database.Work(ctx, func(tx *db.Tx) error {
		zones, err := tx.TimeZones(ctx)
		if err != nil {
			return err
		}
		zones, days := morning(zones, now)
		if len(zones) == 0 {
			return nil
		}
		all, err = tx.Reminders(ctx, gen.RemindersParams{Zones: zones, Days: days})
		return err
	}); err != nil {
		return err
	}
	for len(all) > 0 { // each workspace by itself, because others wait for the numbers of its events
		n := 1
		for n < len(all) && all[n].WorkspaceID == all[0].WorkspaceID {
			n++
		}
		if err := w.remind(ctx, all[:n], now); err != nil {
			return err
		}
		all = all[n:]
	}
	return nil
}

// morning keeps the time zones in which reminders come now, each with the day that it is there.
func morning(zones []string, now time.Time) (where, days []string) {
	for _, zone := range zones {
		place, err := time.LoadLocation(zone)
		if err != nil {
			place = time.UTC // a name that has gone out of use since it was chosen
		}
		local := now.In(place)
		if local.Hour() >= remindFrom && local.Hour() < remindUntil {
			where = append(where, zone)
			days = append(days, local.Format(time.DateOnly))
		}
	}
	return where, days
}

// remind tells the people of one workspace. The database is asked what each of them may open at this moment.
func (w *reminder) remind(ctx context.Context, all []gen.RemindersRow, now time.Time) error {
	workspace := all[0].WorkspaceID
	return w.database.Work(ctx, func(tx *db.Tx) error {
		sees := map[[2]uuid.UUID]bool{}
		var acting uuid.UUID
		for _, r := range all {
			key := [2]uuid.UUID{r.UserID, r.ProjectID}
			if _, asked := sees[key]; asked {
				continue
			}
			if r.UserID != acting {
				acting = r.UserID
				if err := tx.ActAs(ctx, gen.ActAsParams{UserID: acting, WorkspaceID: workspace}); err != nil {
					return err
				}
			}
			var err error
			if sees[key], err = tx.MayOpen(ctx, r.ProjectID); err != nil {
				return err
			}
		}
		if err := tx.ActAsNobody(ctx); err != nil {
			return err
		}
		// One event for each person, however much they are reminded of: an open page that misses too many loads everything again.
		var events []feed.Kind
		var last uuid.UUID
		for _, r := range all {
			if !sees[[2]uuid.UUID{r.UserID, r.ProjectID}] {
				continue
			}
			told, err := tx.Remind(ctx, gen.RemindParams{Workspace: workspace, Person: r.UserID, Kind: r.Kind, Project: &r.ProjectID, Task: &r.TaskID, Key: r.Key, Now: now})
			if err != nil {
				return err
			}
			if len(told) > 0 && r.UserID != last { // they come sorted by person
				last = r.UserID
				events = append(events, feed.NotificationCreated{Person: r.UserID, Notification: told[0]})
			}
		}
		if len(events) == 0 {
			return nil
		}
		return feed.Add(ctx, tx, feed.Origin{Workspace: workspace, Via: "system"}, events...)
	})
}
