package tasks

import (
	"context"
	"regexp"
	"slices"

	"github.com/google/uuid"

	"github.com/KevinPanchal2444/taskpro/server/internal/access"
	"github.com/KevinPanchal2444/taskpro/server/internal/db"
	"github.com/KevinPanchal2444/taskpro/server/internal/db/gen"
	"github.com/KevinPanchal2444/taskpro/server/internal/identity"
)

// Watch lets somebody hear about a task. For another person one needs the right to edit it, and whoever has stopped by
// themselves stays off.
func Watch(ctx context.Context, tx *db.Tx, me, person, task uuid.UUID) error {
	if person == me {
		return done(tx.ChooseWatching(ctx, gen.ChooseWatchingParams{Task: task}))
	}
	project, err := tx.ProjectOfTask(ctx, task)
	if err != nil {
		return db.Found(err)
	}
	if err := tx.May(ctx, access.TasksEdit, project); err != nil {
		return err
	}
	if sees, err := tx.SeesProject(ctx, gen.SeesProjectParams{Project: project, Person: person}); err != nil {
		return err
	} else if !sees {
		return identity.Invalid{{Field: "user_id", Code: "no_access", Message: "This person cannot see the project. Add them to it first"}}
	}
	return done(tx.Watch(ctx, gen.WatchParams{Task: task, Person: person}))
}

// StopWatching is remembered, so that a further comment does not switch it on again.
func StopWatching(ctx context.Context, tx *db.Tx, task uuid.UUID) error {
	return done(tx.ChooseWatching(ctx, gen.ChooseWatchingParams{Task: task, Stopped: true}))
}

var mention = regexp.MustCompile(`\[@\]\(user:([0-9a-f-]{36})\)`)

// mentioned finds the people whom a text names and whom it did not name before.
func mentioned(was, becomes string) []uuid.UUID {
	var people []uuid.UUID
	for _, found := range mention.FindAllStringSubmatch(becomes, -1) {
		if id, err := uuid.Parse(found[1]); err == nil && !slices.Contains(people, id) {
			people = append(people, id)
		}
	}
	for _, found := range mention.FindAllStringSubmatch(was, -1) {
		people = slices.DeleteFunc(people, func(id uuid.UUID) bool { return id.String() == found[1] })
	}
	return people
}
