package identity

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/KevinPanchal2444/taskpro/server/internal/access"
	"github.com/KevinPanchal2444/taskpro/server/internal/db"
	"github.com/KevinPanchal2444/taskpro/server/internal/db/gen"
	"github.com/KevinPanchal2444/taskpro/server/internal/feed"
	"github.com/KevinPanchal2444/taskpro/server/internal/mail"
)

// What an instance administrator does with the accounts of others, with the settings, and with workspaces that nobody
// else can help any more.

// ErrOnlyOwner means that workspaces would have no active owner without this person.
var ErrOnlyOwner = errors.New("this person is the only owner of a workspace")

// administer runs a change by an instance administrator who has just confirmed, and who was neither thrown out nor
// deprived of the right a moment ago. All these changes wait for each other.
func (a *Accounts) administer(ctx context.Context, s Session, then func(tx *db.Tx, now time.Time, present InstanceSettings) error) error {
	if err := a.Confirmed(s); err != nil {
		return err
	}
	return a.db.Auth(ctx, func(tx *db.Tx) error {
		present, err := tx.LockInstance(ctx)
		if err != nil {
			return err
		}
		still, err := tx.StillAdmin(ctx, s.ID)
		if err != nil {
			return err
		}
		if !still {
			return ErrRefused
		}
		return then(tx, a.now(), InstanceSettings(present))
	})
}

// recordBy is record for what an administrator has done to the account of somebody else, or to the settings.
func recordBy(ctx context.Context, tx *db.Tx, c Client, now time.Time, kind string, by, user uuid.UUID, changes map[string][2]any) error {
	agent := c.agent()
	event := gen.AddSecurityEventParams{Now: now, Kind: kind, UserID: &user, ActorID: &by, Ip: c.ip(), UserAgent: &agent}
	if changes != nil {
		var err error
		if event.Changes, err = json.Marshal(changes); err != nil {
			return err
		}
	}
	return tx.AddSecurityEvent(ctx, event)
}

// InstanceSettings is what an instance administrator can change while the server runs.
type InstanceSettings = gen.InstanceSettingsRow

// InstanceSettings also answers how many people the switches about the sign-in concern.
func (a *Accounts) InstanceSettings(ctx context.Context) (s InstanceSettings, without gen.PeopleWithoutRow, err error) {
	err = a.db.Auth(ctx, func(tx *db.Tx) (err error) {
		if s, err = tx.InstanceSettings(ctx); err != nil {
			return err
		}
		without, err = tx.PeopleWithout(ctx)
		return err
	})
	return s, without, err
}

// ChangeInstanceSettings gives change the present settings.
func (a *Accounts) ChangeInstanceSettings(ctx context.Context, c Client, s Session, change func(*InstanceSettings)) error {
	return a.administer(ctx, s, func(tx *db.Tx, now time.Time, old InstanceSettings) error {
		becomes := old
		change(&becomes)
		becomes.Name = strings.TrimSpace(becomes.Name)
		var faults Invalid
		faults.CheckName("name", becomes.Name, longestName)
		if becomes.WhoCreatesWorkspaces != "admins" && becomes.WhoCreatesWorkspaces != "everyone" {
			faults.Refuse("who_creates_workspaces", "invalid", "Expected admins or everyone")
		}
		between := func(field string, value, least, most int32) {
			if value < least || value > most {
				faults.Refuse(field, "invalid", fmt.Sprintf("Expected a number from %d to %d", least, most))
			}
		}
		between("security_log_days", becomes.SecurityLogDays, 30, 3650)
		between("min_password_length", becomes.MinPasswordLength, ShortestEver, 64)
		if old.PasswordSignIn && !becomes.PasswordSignIn {
			exists, err := tx.AnyProvider(ctx)
			if err != nil {
				return err
			}
			if !exists {
				faults.Refuse("password_sign_in", "no_provider", "Without a provider that is switched on, only instance administrators could still sign in")
			}
		}
		if faults != nil {
			return faults
		}
		changes := map[string][2]any{}
		for field, pair := range map[string][2]any{"name": {old.Name, becomes.Name}, "who_creates_workspaces": {old.WhoCreatesWorkspaces, becomes.WhoCreatesWorkspaces},
			"security_log_days": {old.SecurityLogDays, becomes.SecurityLogDays}, "min_password_length": {old.MinPasswordLength, becomes.MinPasswordLength},
			"password_sign_in": {old.PasswordSignIn, becomes.PasswordSignIn}, "totp_required": {old.TotpRequired, becomes.TotpRequired}} {
			if pair[0] != pair[1] {
				changes[field] = pair
			}
		}
		if len(changes) == 0 {
			return nil
		}
		if err := tx.ChangeInstance(ctx, gen.ChangeInstanceParams{Name: becomes.Name, WhoCreatesWorkspaces: becomes.WhoCreatesWorkspaces, SecurityLogDays: becomes.SecurityLogDays,
			MinPasswordLength: becomes.MinPasswordLength, PasswordSignIn: becomes.PasswordSignIn, TotpRequired: becomes.TotpRequired, Now: now}); err != nil {
			return err
		}
		return recordBy(ctx, tx, c, now, "settings_changed", s.UserID, s.UserID, changes)
	})
}

// After is where a page of a list by name begins: behind the last row of the page before, as it was then.
type After struct {
	ID   *uuid.UUID // nil: with the first one
	Name string
}

// People lists the accounts, by name. words is a part of the name or of the address.
func (a *Accounts) People(ctx context.Context, words string, after After, limit int32) (list []gen.PeopleOfInstanceRow, err error) {
	err = a.db.AuthQuery(ctx, func(q *gen.Queries) (err error) {
		list, err = q.PeopleOfInstance(ctx, gen.PeopleOfInstanceParams{Words: strings.TrimSpace(words), After: after.ID, AfterName: after.Name, Most: limit})
		return err
	})
	return list, err
}

// PersonChange leaves unchanged what is nil. WithoutOwner are the workspaces of which the administrator knows that they
// will have no active owner.
type PersonChange struct {
	Active, Admin *bool
	WithoutOwner  []uuid.UUID
}

// ChangePerson deactivates an account or lets it in again, and gives or takes the right to look after the installation.
func (a *Accounts) ChangePerson(ctx context.Context, c Client, s Session, id uuid.UUID, change PersonChange) error {
	return a.administer(ctx, s, func(tx *db.Tx, now time.Time, _ InstanceSettings) error {
		off := change.Active != nil && !*change.Active
		var owned []gen.OwnedWorkspacesRow
		if off {
			if id == s.UserID {
				return Invalid{{"active", "self", "Nobody can deactivate themselves. Ask another instance administrator"}}
			}
			var err error
			if owned, err = lockOwned(ctx, tx, id); err != nil { // before the person, like everybody who changes a workspace
				return err
			}
		}
		person, err := tx.PersonToChange(ctx, id)
		if err != nil {
			return db.Found(err)
		}
		switch {
		case off && person.Active:
			if err := deactivate(ctx, tx, c, now, s.UserID, id, owned, change.WithoutOwner); err != nil {
				return err
			}
			// Whoever lets the account in again later should decide anew about this right.
			change.Admin = new(false)
		case change.Active != nil && *change.Active && !person.Active:
			if err := tx.SetActive(ctx, gen.SetActiveParams{ID: id, Active: true, Now: now}); err != nil {
				return err
			}
			if err := recordBy(ctx, tx, c, now, "activated", s.UserID, id, nil); err != nil {
				return err
			}
			person.Active = true
		}
		if change.Admin == nil || *change.Admin == person.IsInstanceAdmin {
			return nil
		}
		kind := "made_admin"
		if !*change.Admin {
			kind = "admin_ended"
			if other, err := tx.OtherAdmin(ctx, id); err != nil {
				return err
			} else if !other {
				return Invalid{{"is_instance_admin", "last", "The installation needs an instance administrator. Make somebody else one first"}}
			}
		} else if !person.Active {
			return Invalid{{"is_instance_admin", "deactivated", "This account is deactivated. Activate it first"}}
		}
		if err := tx.SetInstanceAdmin(ctx, gen.SetInstanceAdminParams{ID: id, IsInstanceAdmin: *change.Admin, Now: now}); err != nil {
			return err
		}
		return recordBy(ctx, tx, c, now, kind, s.UserID, id, nil)
	})
}

// lockOwned makes every other change of the members wait in all workspaces of which somebody is an owner. Otherwise the
// last other owner could leave one at the same moment.
func lockOwned(ctx context.Context, tx *db.Tx, person uuid.UUID) ([]gen.OwnedWorkspacesRow, error) {
	owned, err := tx.OwnedWorkspaces(ctx, person)
	if err != nil {
		return nil, err
	}
	for _, w := range owned {
		if err := tx.LockWorkspaceToJoin(ctx, w.WorkspaceID); err != nil {
			return nil, err
		}
	}
	return owned, nil
}

func deactivate(ctx context.Context, tx *db.Tx, c Client, now time.Time, by, person uuid.UUID, locked []gen.OwnedWorkspacesRow, withoutOwner []uuid.UUID) error {
	owned, err := tx.OwnedWorkspaces(ctx, person) // again, because others may have changed something until the locks were there
	if err != nil {
		return err
	}
	for _, w := range owned {
		if !slices.ContainsFunc(locked, func(l gen.OwnedWorkspacesRow) bool { return l.WorkspaceID == w.WorkspaceID }) {
			return db.ErrBusy // somebody has just made this person an owner there
		}
		if !w.HasOther && !slices.Contains(withoutOwner, w.WorkspaceID) {
			return ErrOnlyOwner
		}
	}
	if err := tx.SetActive(ctx, gen.SetActiveParams{ID: person, Now: now}); err != nil {
		return err
	}
	if err := endSignIns(ctx, tx, now, person, uuid.Nil); err != nil {
		return err
	}
	if err := tx.EndLinks(ctx, gen.EndLinksParams{UserID: person, Now: &now}); err != nil {
		return err
	}
	if err := recordBy(ctx, tx, c, now, "deactivated", by, person, nil); err != nil {
		return err
	}
	// Otherwise they would work again with the account.
	return endTokens(ctx, tx, c, now, by, person)
}

// endSignIns signs somebody out in all browsers and apps. keep is the session that goes on, if there is one.
func endSignIns(ctx context.Context, tx *db.Tx, now time.Time, person, keep uuid.UUID) error {
	if _, err := tx.EndOtherSessions(ctx, gen.EndOtherSessionsParams{UserID: person, Keep: keep, Now: &now}); err != nil {
		return err
	}
	return tx.EndAppCodes(ctx, person) // an app could still make a session of one
}

// EndSessionsOf signs somebody out everywhere. Administrators who do it to themselves keep the session in use.
func (a *Accounts) EndSessionsOf(ctx context.Context, c Client, s Session, id uuid.UUID) error {
	return a.administer(ctx, s, func(tx *db.Tx, now time.Time, _ InstanceSettings) error {
		if _, err := tx.PersonToChange(ctx, id); err != nil {
			return db.Found(err)
		}
		if err := endSignIns(ctx, tx, now, id, s.ID); err != nil {
			return err
		}
		return recordBy(ctx, tx, c, now, "signed_out_by_admin", s.UserID, id, nil)
	})
}

// ResetSecondStepOf switches the second step off for somebody who has lost the phone and the recovery codes. The answer
// for somebody without one is access.ErrHidden.
func (a *Accounts) ResetSecondStepOf(ctx context.Context, c Client, s Session, id uuid.UUID) error {
	return a.administer(ctx, s, func(tx *db.Tx, now time.Time, _ InstanceSettings) error {
		if err := tx.ClearThrottle(ctx, codesOfDay(id)); err != nil { // the counter before the person, as in EnterCode
			return err
		}
		if _, err := tx.PersonToChange(ctx, id); err != nil {
			return db.Found(err)
		}
		if err := removeSecondStep(ctx, tx, id); err != nil {
			return err
		}
		return recordBy(ctx, tx, c, now, "second_step_reset", s.UserID, id, nil)
	})
}

// SecurityLog lists the sign-ins and changes of all accounts, the newest first.
func (a *Accounts) SecurityLog(ctx context.Context, ask gen.SecurityLogParams) (list []gen.SecurityLogRow, err error) {
	err = a.db.AuthQuery(ctx, func(q *gen.Queries) (err error) { list, err = q.SecurityLog(ctx, ask); return err })
	return list, err
}

// WorkspaceSize is how much is in a workspace. An instance administrator sees nothing else of what is inside.
type WorkspaceSize struct {
	WorkspaceID              uuid.UUID
	People, Tasks, FileBytes int64
}

// Workspaces lists all workspaces of the installation by name, also deleted ones that can still be restored.
func (a *Accounts) Workspaces(ctx context.Context, s Session, words string, after After, limit int32) (list []gen.WorkspacesOfInstanceRow, sizes map[uuid.UUID]WorkspaceSize, err error) {
	sizes = map[uuid.UUID]WorkspaceSize{}
	err = a.db.Auth(ctx, func(tx *db.Tx) error {
		if list, err = tx.WorkspacesOfInstance(ctx, gen.WorkspacesOfInstanceParams{Words: strings.TrimSpace(words), After: after.ID, AfterName: after.Name, Most: limit}); err != nil {
			return err
		}
		ids := make([]uuid.UUID, len(list))
		for i, w := range list {
			ids[i] = w.ID
		}
		if err := tx.ActAs(ctx, gen.ActAsParams{UserID: s.UserID}); err != nil { // the function answers only administrators
			return err
		}
		// shortcut: it counts all workspaces for every page; let it take the ids when an installation has thousands of them.
		rows, err := tx.Query(ctx, `-- name: WorkspaceSizes
			select workspace_id, people, tasks, file_bytes::bigint from app.workspace_sizes() where workspace_id = any ($1)`, ids)
		if err != nil {
			return err
		}
		all, err := pgx.CollectRows(rows, pgx.RowToStructByPos[WorkspaceSize])
		for _, size := range all {
			sizes[size.WorkspaceID] = size
		}
		return err
	})
	return list, sizes, err
}

// RestoreWorkspace brings back one that was deleted. The database refuses it after 30 days.
func (a *Accounts) RestoreWorkspace(ctx context.Context, c Client, s Session, id uuid.UUID) error {
	return a.administer(ctx, s, func(tx *db.Tx, _ time.Time, _ InstanceSettings) error {
		if err := tx.LockWorkspaceToJoin(ctx, id); err != nil {
			return err
		}
		n, err := tx.RestoreWorkspace(ctx, id)
		if code, _ := db.Refused(err); code == "42501" || err == nil && n == 0 {
			return access.ErrHidden
		}
		if err != nil {
			return err
		}
		if some, err := tx.HasMembers(ctx, id); err != nil {
			return err
		} else if !some {
			return Invalid{{"id", "nobody_left", "Everybody who was in this workspace has deleted their account, so nobody could use it"}}
		}
		return tell(ctx, tx, feed.Origin{Via: "web", IP: c.IP}, s.UserID, id, feed.WorkspaceRestored{})
	})
}

// NameOwner makes a member the owner of a workspace that has no active one any more. Everybody who manages it gets a
// mail, so that no administrator of the installation can take one over in silence.
func (a *Accounts) NameOwner(ctx context.Context, c Client, s Session, workspace, person uuid.UUID) error {
	return a.administer(ctx, s, func(tx *db.Tx, now time.Time, _ InstanceSettings) error {
		if err := tx.LockWorkspaceToJoin(ctx, workspace); err != nil {
			return err
		}
		owned, err := tx.WorkspaceOwned(ctx, workspace)
		if err != nil {
			return db.Found(err)
		}
		if owned {
			return Invalid{{"user_id", "has_owner", "This workspace has an active owner, who can name others"}}
		}
		if _, err := tx.LockPerson(ctx, person); err != nil {
			return db.Found(err)
		}
		was, err := tx.MemberToOwn(ctx, gen.MemberToOwnParams{WorkspaceID: workspace, UserID: person})
		if err != nil {
			return db.Found(err)
		}
		if err := tx.MakeOwner(ctx, gen.MakeOwnerParams{WorkspaceID: workspace, UserID: person}); err != nil {
			return err
		}
		managers, err := tx.WhoManages(ctx, workspace)
		if err != nil {
			return err
		}
		for _, manager := range managers {
			if err := tx.Queue(ctx, mail.Job{Mail: mail.OwnerNamed, ID: manager, Workspace: workspace, Owner: person}); err != nil {
				return err
			}
		}
		if err := recordBy(ctx, tx, c, now, "owner_named", s.UserID, person, nil); err != nil {
			return err
		}
		old := feed.Given{Role: was.Role}
		if was.RoleID != nil {
			old.Own = &feed.OwnRole{ID: *was.RoleID, Name: *was.RoleName}
		}
		return tell(ctx, tx, feed.Origin{Via: "web", IP: c.IP}, s.UserID, workspace, feed.MemberRoleChanged{Person: person, Old: old, New: feed.Given{Role: "owner"}}, feed.AccessChanged{Person: person})
	})
}

// Jobs lists what waits or has failed for good, the newest first. before is the last number of the page before.
func (a *Accounts) Jobs(ctx context.Context, ask gen.JobsOfInstanceParams) (list []gen.JobsOfInstanceRow, err error) {
	err = a.db.AuthQuery(ctx, func(q *gen.Queries) (err error) { list, err = q.JobsOfInstance(ctx, ask); return err })
	return list, err
}

// TestMail sends somebody a mail that says only that mails arrive.
func (a *Accounts) TestMail(ctx context.Context, user uuid.UUID) error {
	return a.db.Auth(ctx, func(tx *db.Tx) error { return tx.Queue(ctx, mail.Job{Mail: mail.Test, ID: user}) })
}
