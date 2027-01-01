package workspaces

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"golang.org/x/text/unicode/norm"

	"github.com/KevinPanchal2444/taskpro/server/internal/access"
	"github.com/KevinPanchal2444/taskpro/server/internal/db"
	"github.com/KevinPanchal2444/taskpro/server/internal/db/gen"
	"github.com/KevinPanchal2444/taskpro/server/internal/feed"
	"github.com/KevinPanchal2444/taskpro/server/internal/identity"
)

const mostRoles = 100

// ErrRoleTaken means a name, whatever its capital letters.
var ErrRoleTaken = errors.New("another role has this name")

// RoleInUse says how many people need another role before this one can go. Hidden counts the projects with such people in
// which the person who asks may not change roles; perhaps they do not even know of them.
type RoleInUse struct{ People, Hidden int }

func (e RoleInUse) Error() string {
	return fmt.Sprintf("%d people have this role, and %d projects are out of reach", e.People, e.Hidden)
}

// Wish is the role that somebody should get: a fixed one by its name, or one of the workspace's own by its id.
type Wish struct {
	Role string
	Own  *uuid.UUID
}

// Find turns a wish into what stands in the database and in the events. It does not ask whether the person may give it.
func (w Wish) Find(ctx context.Context, tx *db.Tx, scope string) (feed.Given, error) {
	if w.Own == nil {
		if w.Role == "" {
			return feed.Given{}, identity.Invalid{{Field: "role", Code: "required", Message: "Choose a role"}}
		}
		return feed.Given{Role: w.Role}, nil
	}
	if w.Role != "" {
		return feed.Given{}, identity.Invalid{{Field: "role", Code: "invalid", Message: "Send either role or role_id"}}
	}
	name, err := tx.RoleToGive(ctx, gen.RoleToGiveParams{ID: *w.Own, Scope: scope})
	if errors.Is(err, pgx.ErrNoRows) {
		return feed.Given{}, identity.Invalid{{Field: "role_id", Code: "unknown", Message: "There is no such role"}}
	}
	return Given(map[string]string{"workspace": "member", "project": "viewer"}[scope], w.Own, &name), err
}

// Given is the role that stands in a row: role, role_id and the name of the own role.
func Given(role string, own *uuid.UUID, name *string) feed.Given {
	if own == nil || name == nil {
		return feed.Given{Role: role}
	}
	return feed.Given{Role: role, Own: &feed.OwnRole{ID: *own, Name: *name}}
}

// IDOf is what belongs into the column role_id.
func IDOf(g feed.Given) *uuid.UUID {
	if g.Own == nil {
		return nil
	}
	return &g.Own.ID
}

// Same compares two roles, whatever their names.
func Same(a, b feed.Given) bool {
	return a.Role == b.Role && (a.Own == nil) == (b.Own == nil) && (a.Own == nil || a.Own.ID == b.Own.ID)
}

// plainLetters are the ones behind which another alphabet hides a letter of a fixed name. Some look different as a capital.
var plainLetters = strings.NewReplacer(
	"А", "a", "Α", "a", "а", "a", "α", "a", "ɑ", "a", "ᴀ", "a", "В", "b", "Β", "b", "ʙ", "b", "С", "c", "с", "c", "ϲ", "c", "Ϲ", "c", "ᴄ", "c",
	"ԁ", "d", "ɖ", "d", "ᴅ", "d", "Е", "e", "Ε", "e", "е", "e", "ᴇ", "e", "ɡ", "g", "Ԍ", "g", "ɢ", "g",
	"І", "i", "Ι", "i", "і", "i", "ι", "i", "ɩ", "i", "ı", "i", "ɪ", "i", "М", "m", "Μ", "m", "м", "m", "ᴍ", "m",
	"Ν", "n", "ո", "n", "п", "n", "ɴ", "n", "О", "o", "Ο", "o", "о", "o", "ο", "o", "օ", "o", "ᴏ", "o", "г", "r", "ʀ", "r",
	"Ѕ", "s", "ѕ", "s", "ꜱ", "s", "Т", "t", "Τ", "t", "т", "t", "τ", "t", "ᴛ", "t", "υ", "u", "ս", "u", "ʋ", "u", "ᴜ", "u",
	"Ѵ", "v", "ѵ", "v", "ν", "v", "ᴠ", "v", "Ԝ", "w", "ԝ", "w", "ᴡ", "w")

// looksLike is a name as the eye reads it: without what cannot be seen and without marks, and in plain small letters.
// It knows the usual tricks, not every one, and that is enough: the name of a role gives nobody a right.
func looksLike(name string) string {
	seen := strings.Map(func(r rune) rune {
		if r == '\u2800' || unicode.IsSpace(r) || unicode.In(r, unicode.Cf, unicode.Mn, unicode.Other_Default_Ignorable_Code_Point) {
			return -1
		}
		return r
	}, norm.NFKD.String(name))
	return strings.ToLower(plainLetters.Replace(seen))
}

// fixedNames are what the fixed roles are called. An own role with such a name would be taken for one of them, in lists and
// in the audit log.
var fixedNames = []string{"owner", "admin", "administrator", "member", "guest", "manager", "contributor", "commenter", "viewer"}

func checkRole(scope string, name *string, permissions *[]string) error {
	var faults identity.Invalid
	*name = strings.TrimSpace(*name)
	faults.CheckName("name", *name, 40)
	if slices.Contains(fixedNames, looksLike(*name)) {
		faults.Refuse("name", "reserved", "One of the fixed roles has this name, or looks the same")
	}
	sorted, wrong, missing := access.All().ForOwnRole(scope, *permissions)
	switch {
	case wrong != "":
		faults.Refuse("permissions", "invalid", "A role of this kind cannot allow "+wrong)
	case missing != "":
		faults.Refuse("permissions", "required", "This needs "+missing+" as well")
	}
	*permissions = sorted
	if faults != nil {
		return faults
	}
	return nil
}

func roleDone(rows int64, err error) error {
	switch _, constraint := db.Refused(err); constraint {
	case "roles_name":
		return ErrRoleTaken
	case "role_held":
		return identity.Invalid{{Field: "permissions", Code: "held", Message: "You have this role in a project yourself, and there it would allow you more than now. Join that project first. A deleted one counts for 30 days"}}
	}
	return done(rows, err)
}

// AddRole makes a role. The database refuses one that allows more than the person may do themselves.
func AddRole(ctx context.Context, tx *db.Tx, by Actor, scope, name string, permissions []string) (id uuid.UUID, err error) {
	if err := checkRole(scope, &name, &permissions); err != nil {
		return id, err
	}
	if err := lock(ctx, tx, access.RolesManage); err != nil {
		return id, err
	}
	all, err := tx.Roles(ctx)
	if err != nil {
		return id, err
	}
	if len(all) >= mostRoles {
		return id, identity.Invalid{{Field: "name", Code: "too_many", Message: fmt.Sprintf("A workspace can have %d roles of its own. Delete one first", mostRoles)}}
	}
	if id, err = tx.AddRole(ctx, gen.AddRoleParams{Scope: scope, Name: name, Permissions: permissions}); err != nil {
		return id, roleDone(0, err)
	}
	return id, feed.Add(ctx, tx, by.Origin, feed.RoleCreated{Role: id, Scope: scope, Name: name, Permissions: permissions})
}

// ChangeRole leaves unchanged what is nil. It counts at once for everybody who has the role.
func ChangeRole(ctx context.Context, tx *db.Tx, by Actor, id uuid.UUID, name *string, permissions []string) error {
	if err := lock(ctx, tx, access.RolesManage); err != nil {
		return err
	}
	was, err := tx.RoleToChange(ctx, id)
	if err != nil {
		return db.Found(err)
	}
	becomes := gen.ChangeRoleItselfParams{ID: id, Name: was.Name, Permissions: was.Permissions}
	if name != nil {
		becomes.Name = *name
	}
	if permissions != nil {
		becomes.Permissions = permissions
	}
	if err := checkRole(was.Scope, &becomes.Name, &becomes.Permissions); err != nil {
		return err
	}
	change := feed.RoleUpdated{Role: id, Scope: was.Scope, Name: becomes.Name, Added: without(becomes.Permissions, was.Permissions), Removed: without(was.Permissions, becomes.Permissions)}
	if becomes.Name != was.Name {
		change.OldName = was.Name
	}
	events := []feed.Kind{change}
	if len(change.Added)+len(change.Removed) > 0 {
		holders, err := tx.RoleHolders(ctx, id)
		if err != nil {
			return err
		}
		events = append(events, reload(holders)...)
	} else if change.OldName == "" {
		return feed.ErrUnchanged
	}
	if len(change.Removed) > 0 {
		if events, err = endedWith(ctx, tx, id, events); err != nil {
			return err
		}
	}
	if err := done(1, feed.Add(ctx, tx, by.Origin, events...)); err != nil { // before, while the person still may tell of it
		return err
	}
	return roleDone(tx.ChangeRoleItself(ctx, becomes))
}

func without(all, others []string) []string {
	return slices.DeleteFunc(slices.Clone(all), func(p string) bool { return slices.Contains(others, p) })
}

// reload tells everybody who has a role, once, to load their rights again.
func reload(holders []gen.RoleHoldersRow) (events []feed.Kind) {
	told := map[uuid.UUID]bool{}
	for _, h := range holders {
		if !told[h.Person] {
			told[h.Person] = true
			events = append(events, feed.AccessChanged{Person: h.Person})
		}
	}
	return events
}

// endedWith adds the events for the open invitations of everybody who has a role. The database cancels them together with
// the change that follows, see withEnded.
func endedWith(ctx context.Context, tx *db.Tx, role uuid.UUID, events []feed.Kind) ([]feed.Kind, error) {
	ids, err := tx.InvitationsByRole(ctx, role)
	for _, id := range ids {
		events = append(events, feed.InvitationCancelled{Invitation: id})
	}
	return events, err
}

// DeleteRole gives everybody who has the role another one, moveTo, which is the name of a fixed role or the id of an own one.
func DeleteRole(ctx context.Context, tx *db.Tx, by Actor, id uuid.UUID, moveTo string) error {
	if err := lock(ctx, tx, access.RolesManage); err != nil {
		return err
	}
	was, err := tx.RoleToChange(ctx, id)
	if err != nil {
		return db.Found(err)
	}
	holders, err := tx.RoleHolders(ctx, id)
	if err != nil {
		return err
	}
	change, events := feed.RoleDeleted{Role: id, Scope: was.Scope, Name: was.Name}, reload(holders)
	if len(holders) > 0 {
		hidden := map[uuid.UUID]bool{}
		for _, h := range holders {
			if !h.Reachable {
				hidden[h.Project] = true
			}
		}
		if len(hidden) > 0 || moveTo == "" {
			return RoleInUse{People: len(events), Hidden: len(hidden)}
		}
		becomes, err := replacement(ctx, tx, was.Scope, id, moveTo)
		if err != nil {
			return err
		}
		change.MovedTo = &becomes
		old := Given(map[string]string{"workspace": "member", "project": "viewer"}[was.Scope], &id, &was.Name)
		for _, h := range holders {
			if was.Scope == "workspace" {
				events = append(events, feed.MemberRoleChanged{Person: h.Person, Old: old, New: becomes})
			} else {
				events = append(events, feed.ProjectMemberChanged{Project: h.Project, Person: h.Person, Old: old, New: becomes})
			}
		}
		if becomes.Role != "manager" { // as when one of them gets another role
			if events, err = endedWith(ctx, tx, id, events); err != nil {
				return err
			}
		}
	}
	// Before anything changes, because the person may have a project only through this role, and then may not tell of it any more.
	if err := done(1, feed.Add(ctx, tx, by.Origin, append([]feed.Kind{change}, events...)...)); err != nil {
		return err
	}
	if len(holders) > 0 {
		becomes := *change.MovedTo
		var n int64
		if was.Scope == "workspace" {
			if err := tx.May(ctx, access.MembersManage, uuid.Nil); err != nil {
				return err
			}
			n, err = tx.ReplaceMemberRole(ctx, gen.ReplaceMemberRoleParams{Was: &id, Role: becomes.Role, Becomes: IDOf(becomes)})
		} else {
			n, err = tx.ReplaceProjectRole(ctx, gen.ReplaceProjectRoleParams{Was: id, Role: becomes.Role, Becomes: IDOf(becomes)})
		}
		if err == nil && n != int64(len(holders)) { // somebody has more than the person may take or give
			return access.ErrForbidden
		}
		if err := done(n, err); err != nil {
			return err
		}
	}
	return done(tx.DeleteRole(ctx, id))
}

func replacement(ctx context.Context, tx *db.Tx, scope string, old uuid.UUID, moveTo string) (feed.Given, error) {
	fixed := map[string][]string{"workspace": {"admin", "member", "guest"}, "project": {"manager", "contributor", "commenter", "viewer"}}[scope]
	if slices.Contains(fixed, moveTo) {
		return feed.Given{Role: moveTo}, nil
	}
	if own, err := uuid.Parse(moveTo); err == nil && own != old {
		if becomes, err := (Wish{Own: &own}).Find(ctx, tx, scope); err == nil {
			return becomes, nil
		}
	}
	return feed.Given{}, identity.Invalid{{Field: "move_to", Code: "unknown", Message: "Choose another role of the same kind"}}
}
