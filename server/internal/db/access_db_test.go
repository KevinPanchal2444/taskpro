package db_test

import (
	"context"
	"errors"
	"maps"
	"slices"
	"testing"

	"github.com/google/uuid"

	"github.com/KevinPanchal2444/taskpro/server/internal/access"
	"github.com/KevinPanchal2444/taskpro/server/internal/db"
	"github.com/KevinPanchal2444/taskpro/server/internal/db/dbtest"
)

// May gives the answer that permissions.json gives, for each person, project and permission. Not parallel, like all
// tests that open the database as the server.
func TestMay(t *testing.T) {
	d, admin := open(t, "may")
	dbtest.Fill(t, admin)
	ask := func(who, workspace string, compare func(may func(access.Permission, string) error)) {
		t.Helper()
		as := db.Who{User: uuid.MustParse(id(who))}
		if workspace != "" {
			as.Workspace = uuid.MustParse(workspace)
		}
		if err := d.Read(t.Context(), as, func(tx *db.Tx) error {
			compare(func(p access.Permission, project string) error {
				return tx.May(t.Context(), p, uuid.MustParse(id(project)))
			})
			return nil
		}); err != nil {
			t.Error(err)
		}
	}
	places := append(slices.Sorted(maps.Keys(projects)), "theirs", "nothing")
	answers := map[error]int{}
	for _, who := range append(slices.Sorted(maps.Keys(people)), "mixed", "gone", "other") {
		ask(who, one, func(may func(access.Permission, string) error) {
			for _, p := range access.All().Permissions {
				asked := places
				if p.Scope != "project" {
					asked = places[:1] // the project makes no difference
				}
				for _, project := range asked {
					got := may(p.Name, project)
					switch p.Scope {
					case "workspace", "project":
						if want := dbtest.Expected(who, p.Name, project); got != want {
							t.Errorf("%s in %s, as %s: want %v, got %v", p.Name, project, who, want, got)
						}
						answers[got]++
					default:
						if got == nil || got == access.ErrHidden || got == access.ErrForbidden {
							t.Errorf("%s is not for the database to answer, but it said %v", p.Name, got)
						}
					}
				}
			}
		})
	}
	t.Logf("%d allowed, %d forbidden, %d hidden", answers[nil], answers[access.ErrForbidden], answers[access.ErrHidden])
	if min(answers[nil], answers[access.ErrForbidden], answers[access.ErrHidden]) < 400 {
		t.Error("the test has lost a part")
	}
	for _, workspace := range []string{"", two, id("nothing")} {
		ask("owner", workspace, func(may func(access.Permission, string) error) {
			for _, p := range []access.Permission{access.WorkspaceRead, access.ProjectRead, access.ProjectDelete} {
				for _, project := range []string{"open", "dele", "theirs"} {
					if got := may(p, project); got != access.ErrHidden {
						t.Errorf("%s in %s with the workspace %q: %v", p, project, workspace, got)
					}
				}
			}
		})
	}

	if _, err := dbtest.Connect(t, admin).Exec(t.Context(), "update workspaces set deleted_at = now() where id = '"+one+"'"); err != nil {
		t.Fatal(err)
	}
	ask("owner", one, func(may func(access.Permission, string) error) {
		if a, b := may(access.WorkspaceRead, ""), may(access.ProjectRead, "open"); a != access.ErrHidden || b != access.ErrHidden {
			t.Errorf("in a deleted workspace: %v, %v", a, b)
		}
	})

	// If the database cannot answer, that is no yes, and no 404 either.
	ctx, cancel := context.WithCancel(t.Context())
	_ = d.Read(ctx, db.Who{User: uuid.MustParse(id("owner")), Workspace: uuid.MustParse(one)}, func(tx *db.Tx) error {
		cancel()
		if err := tx.May(ctx, access.ProjectRead, uuid.MustParse(id("open"))); !errors.Is(err, context.Canceled) {
			t.Errorf("a cancelled question: %v", err)
		}
		return nil
	})
}
