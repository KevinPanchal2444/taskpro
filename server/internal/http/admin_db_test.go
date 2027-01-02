package http

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/KevinPanchal2444/taskpro/server/internal/access"
	"github.com/KevinPanchal2444/taskpro/server/internal/db"
	"github.com/KevinPanchal2444/taskpro/server/internal/db/dbtest"
	"github.com/KevinPanchal2444/taskpro/server/internal/identity"
	"github.com/KevinPanchal2444/taskpro/server/internal/mail"
)

const administration = "/api/v1/admin"

// administrators is the office in which Ann and "other" look after the installation. as signs in anybody else.
func administrators(t *testing.T, name string) (ann *browser, as func(who string) *browser, exec func(string, ...any)) {
	open, exec, _ := office(t, name)
	exec("update auth.users set is_instance_admin = true where id = $1", dbtest.ID("both"))
	ann = open()
	ann.signIn(annsPassword)
	as = func(who string) *browser {
		t.Helper()
		exec("update auth.users set password_hash = (select password_hash from auth.users where id = $1) where id = $2", dbtest.ID("both"), dbtest.ID(who))
		b := open()
		b.want("POST", "/api/v1/auth/sign-in", fmt.Sprintf(`{"email":"%s@x.test","password":%q}`, who, annsPassword), 200, `{"needs":"nothing"}`)
		return b
	}
	return ann, as, exec
}

func accountOf(who string) string { return administration + "/people/" + dbtest.ID(who) }

// getting reads an answer that must be right.
func getting[T any](b *browser, path string) (v T) {
	b.Helper()
	if err := json.Unmarshal(b.want("GET", path, "", 200, "").Body.Bytes(), &v); err != nil {
		b.Fatal(err)
	}
	return v
}

// has asks the database with the rights of the accounts.
func has[T any](b *browser, sql string, args ...any) (v T) {
	b.Helper()
	if err := b.s.DB.Auth(b.Context(), func(tx *db.Tx) error { return tx.QueryRow(b.Context(), sql, args...).Scan(&v) }); err != nil {
		b.Fatal(err, sql)
	}
	return v
}

// Everybody else gets 403, and who has not just confirmed changes nothing. New endpoints are in it by themselves.
func TestAdministrationIsForAdministrators(t *testing.T) {
	ann, as, exec := administrators(t, "http_admin_rights")
	member, nobody := as("member"), &browser{t, ann.s, "192.0.2.200", ""}
	exec("update auth.sessions set confirmed_at = now() - interval '11 minutes'")
	exec("insert into auth.identity_providers (id, name, issuer, client_id, client_secret_sealed) values ($1, 'x', 'https://x.test', 'x', 'x')", dbtest.ID("member2"))
	bodies := map[string]string{"PATCH /settings": `{"totp_required":true}`, "PATCH /people/{id}": `{"active":false}`, "PATCH /providers/{id}": `{"enabled":false}`,
		"POST /providers": `{"name":"x","issuer":"https://x.test","client_id":"x","client_secret":"x"}`}
	changesNothing := []string{"POST /jobs/{id}/retry", "POST /test-mail", "POST /providers/{id}/test"}
	before := has[string](ann, "select md5(string_agg(u::text, '' order by id) || (select s::text from auth.instance_settings s)) from auth.users u")
	asked := 0
	for _, endpoint := range slices.Sorted(maps.Keys(access.All().Endpoints)) {
		method, path, _ := strings.Cut(endpoint, " ")
		short, ours := strings.CutPrefix(path, administration)
		if needs := access.All().Endpoints[endpoint]; ours != slices.Equal(needs, []access.Permission{access.Instance}) {
			t.Errorf("%s needs %v", endpoint, needs)
		}
		if !ours {
			continue
		}
		asked++
		short = method + " " + short
		id := dbtest.ID("member2")
		if strings.Contains(path, "/jobs/") {
			id = "1"
		} else if strings.Contains(path, "/workspaces/") {
			id = dbtest.One
		}
		path = strings.NewReplacer("{id}", id, "{user_id}", dbtest.ID("member2")).Replace(path)
		nobody.want(method, path, bodies[short], 401, "not_signed_in")
		member.want(method, path, bodies[short], 403, `"forbidden"`)
		if method != "GET" && !slices.Contains(changesNothing, short) {
			ann.want(method, path, bodies[short], 403, `"confirmation_required"`)
		}
	}
	if asked < 19 {
		t.Errorf("only %d endpoints were asked", asked)
	}
	if after := has[string](ann, "select md5(string_agg(u::text, '' order by id) || (select s::text from auth.instance_settings s)) from auth.users u"); after != before {
		t.Error("something has changed")
	}
}

func TestInstanceSettings(t *testing.T) {
	ann, as, exec := administrators(t, "http_admin_settings")
	const path = administration + "/settings"
	member := as("member")
	ann.want("GET", path, "", 200, `{"name":"Taskpro","who_creates_workspaces":"admins","security_log_days":365,"min_password_length":15,"password_sign_in":true,"totp_required":false,`)
	for body, part := range map[string]string{
		`{"name":" "}`: `"name"`, `{"name":null}`: `"required"`, `{"name":"a\u202eb"}`: `"name"`, `{"who_creates_workspaces":"nobody"}`: `"who_creates_workspaces"`,
		`{"security_log_days":29}`: `"security_log_days"`, `{"security_log_days":3651}`: `"security_log_days"`, `{"min_password_length":7}`: `"min_password_length"`,
		`{"min_password_length":65}`: `"min_password_length"`, `{"password_sign_in":false}`: `"no_provider"`,
	} {
		ann.want("PATCH", path, body, 422, part)
	}
	ann.want("PATCH", path, `{"name":"Taskpro"}`, 204, "")
	if n := has[int](ann, "select count(*) from auth.security_events where kind = 'settings_changed'"); n != 0 {
		t.Errorf("%d entries for changes that were refused, or none", n)
	}

	member.want("POST", "/api/v1/workspaces", `{"name":"New","slug":"new-one"}`, 403, "forbidden")
	ann.want("PATCH", path, `{"name":" Example ","who_creates_workspaces":"everyone","min_password_length":8,"security_log_days":30}`, 204, "")
	member.want("POST", "/api/v1/workspaces", `{"name":"New","slug":"new-one"}`, 200, "")
	ann.want("GET", "/.well-known/taskpro", "", 200, `"name":"Example"`)
	ann.want("GET", "/.well-known/taskpro", "", 200, `"min_password_length":8`)
	member.want("POST", "/api/v1/me/password", `{"present_password":"`+annsPassword+`","password":"short"}`, 422, `"password"`)
	member.want("POST", "/api/v1/me/password", `{"present_password":"`+annsPassword+`","password":"kelp-oar-91"}`, 204, "")
	ann.want("GET", administration+"/security-events?limit=3", "", 200, `"min_password_length":[15,8]`)

	// Whoever signs in next has to set up a second step, and without passwords only administrators get in.
	people := len(dbtest.People) + 3 // gone, other and mixed
	exec("insert into auth.identity_providers (name, issuer, client_id, client_secret_sealed, enabled) values ('Example', 'https://x.test', 'x', 'x', true)")
	exec("insert into auth.user_identities (provider_id, subject, user_id) select id, '1', $1 from auth.identity_providers", dbtest.ID("pman"))
	ann.want("GET", path, "", 200, fmt.Sprintf(`"people_without_provider":%d,"people_without_second_step":2}`, people-3)) // without two administrators and one who is connected
	ann.want("PATCH", path, `{"totp_required":true,"password_sign_in":false}`, 204, "")
	again := &browser{t, ann.s, "192.0.2.201", ""}
	again.want("POST", "/api/v1/auth/sign-in", `{"email":"member@x.test","password":"kelp-oar-91"}`, 422, "password")
	again.want("POST", "/api/v1/auth/sign-in", `{"email":"ann@example.com","password":"`+annsPassword+`"}`, 200, `{"needs":"set_up"}`)
}

type accountsPage struct {
	Items      []accountItem
	NextCursor *string `json:"next_cursor"`
}

func TestListOfAccounts(t *testing.T) {
	ann, as, exec := administrators(t, "http_admin_people")
	as("member")
	exec("insert into auth.totp (user_id, secret_sealed, activated_at) values ($1, 'x', now())", dbtest.ID("member"))
	exec("update auth.users set deleted_at = now() where id = $1", dbtest.ID("pcom"))

	var all []accountItem
	for cursor := ""; ; {
		page := getting[accountsPage](ann, administration+"/people?limit=7"+cursor)
		all = append(all, page.Items...)
		if page.NextCursor == nil {
			break
		}
		cursor = "&cursor=" + *page.NextCursor
	}
	if want := len(dbtest.People) + 2; len(all) != want || !slices.IsSortedFunc(all, func(a, b accountItem) int { return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)) }) {
		t.Errorf("%d accounts, want %d in the order of their names", len(all), want)
	}
	exec("update auth.users set name = 'Ümit Yılmaz', deactivated_at = now() where id = $1", dbtest.ID("pview"))
	find := func(words string) []accountItem {
		return getting[accountsPage](ann, administration+"/people?q="+words).Items
	}
	if found := find("%C3%9CMIT"); len(found) != 1 || found[0].DeactivatedAt == nil || found[0].LastUsedAt != nil {
		t.Errorf("by a part of the name: %+v", found)
	}
	if found := find("Member@X"); len(found) != 1 || !found[0].HasSecondStep || !found[0].HasPassword || found[0].LastUsedAt == nil || found[0].IsInstanceAdmin {
		t.Errorf("by a part of the address: %+v", found)
	}
	if found := find("%25"); len(found) != 0 {
		t.Errorf("a sign that stands for anything in SQL finds %d", len(found))
	}
	if found := find("other"); len(found) != 1 || len(found[0].OnlyOwnerOf) != 2 || found[0].OnlyOwnerOf[1].Name != "Two" || len(find("owner2")[0].OnlyOwnerOf) != 0 {
		t.Errorf("who alone owns something: %+v", found)
	}
	for _, wrong := range []string{"x", dbtest.ID("both"), dbtest.ID("both") + ".!", dbtest.ID("both") + ".AA", dbtest.ID("both") + "._w", "x.QQ"} { // no id, no name, not written so, a zero, no text
		ann.want("GET", administration+"/people?cursor="+wrong, "", 422, `"cursor"`)
	}

	// Somebody changes their name between two pages, or is gone.
	first := getting[accountsPage](ann, administration+"/people?limit=5")
	exec("update auth.users set name = 'zzzz' where id = $1", first.Items[4].ID)
	rest := getting[accountsPage](ann, administration+"/people?limit=100&cursor="+*first.NextCursor)
	if all := getting[accountsPage](ann, administration+"/people?limit=100"); len(rest.Items) < len(all.Items)-5 {
		t.Errorf("%d people after the first 5 of %d", len(rest.Items), len(all.Items))
	}
}

func TestDeactivating(t *testing.T) {
	ann, as, exec := administrators(t, "http_admin_deactivate")
	admin := as("admin")
	var token struct{ Token string }
	if err := json.Unmarshal(admin.want("POST", "/api/v1/me/tokens", `{"workspace_id":"`+dbtest.One+`","name":"x","scope":"read","days":30}`, 200, "").Body.Bytes(), &token); err != nil {
		t.Fatal(err)
	}
	script := &browser{t, ann.s, "192.0.2.202", "Bearer " + token.Token}
	script.want("GET", inside+dbtest.One, "", 200, "")
	exec("insert into auth.auth_codes (code_hash, user_id, client_id, redirect_uri, code_challenge, through_sso, expires_at) values ('x', $1, 'x', 'x', 'x', false, now() + interval '1 minute')", dbtest.ID("admin"))
	exec("insert into auth.email_tokens (user_id, purpose, expires_at) values ($1, 'reset_password', now() + interval '1 hour')", dbtest.ID("admin"))
	exec("insert into auth.sessions (user_id, kind, token_hash, token_expires_at, expires_at) values ($1, 'app', 'app', now() + interval '1 day', now() + interval '1 day')", dbtest.ID("admin"))

	ann.want("PATCH", accountOf("admin"), `{"active":false}`, 204, "")
	ann.want("PATCH", accountOf("admin"), `{"active":false}`, 204, "") // once more changes nothing
	admin.want("GET", "/api/v1/me", "", 401, "")
	script.want("GET", inside+dbtest.One, "", 401, "")
	if left := has[int](ann, `select (select count(*) from auth.sessions where user_id = $1 and ended_at is null) + (select count(*) from auth.auth_codes where user_id = $1)
		+ (select count(*) from auth.email_tokens where user_id = $1 and used_at is null)`, dbtest.ID("admin")); left != 0 {
		t.Errorf("%d ways in are left", left)
	}
	again := &browser{t, ann.s, "192.0.2.203", ""}
	signIn := fmt.Sprintf(`{"email":"admin@x.test","password":%q}`, annsPassword)
	again.want("POST", "/api/v1/auth/sign-in", signIn, 422, "password")
	ann.want("PATCH", accountOf("admin"), `{"is_instance_admin":true}`, 422, `"deactivated"`)

	ann.want("PATCH", accountOf("admin"), `{"active":true}`, 204, "")
	script.want("GET", inside+dbtest.One, "", 401, "") // a token that was dead stays dead
	admin.want("GET", "/api/v1/me", "", 401, "")
	again.want("POST", "/api/v1/auth/sign-in", signIn, 200, `{"needs":"nothing"}`)
	// The person sees what has happened, but not from where.
	a := again.want("GET", "/api/v1/me/security-events?limit=10", "", 200, `"kind":"deactivated","device":"","ip":""`)
	if strings.Count(a.Body.String(), `"deactivated"`) != 1 || !strings.Contains(a.Body.String(), `"activated"`) {
		t.Error(a.Body)
	}
	// In the workspace it was Ann who ended the token.
	if who := as("owner").audit(dbtest.One, "kind=token.revoked"); len(who.Items) != 1 || who.Items[0].Actor.ID.String() != dbtest.ID("both") {
		t.Errorf("who ended the token: %+v", who)
	}

	ann.want("PATCH", accountOf("both"), `{"active":false}`, 422, `"self"`)
	ann.want("PATCH", accountOf("nobody"), `{"active":false}`, 404, "not_found")
	ann.want("PATCH", accountOf("admin"), `{"active":null}`, 422, `"required"`)
	// "other" is the only owner of two workspaces.
	ann.want("PATCH", accountOf("other"), `{"active":false}`, 409, `"last_owner"`)
	if !has[bool](ann, "select deactivated_at is null and is_instance_admin from auth.users where id = $1", dbtest.ID("other")) {
		t.Error("deactivated without the word for it")
	}
	two := getting[accountsPage](ann, administration+"/people?q=other@").Items[0].OnlyOwnerOf
	if len(two) != 2 {
		t.Fatalf("%+v", two)
	}
	// Only for those that the administrator has been shown.
	ann.want("PATCH", accountOf("other"), fmt.Sprintf(`{"active":false,"without_owner":[%q]}`, two[0].ID), 409, `"last_owner"`)
	ann.want("PATCH", accountOf("other"), fmt.Sprintf(`{"active":false,"without_owner":[%q,%q]}`, two[0].ID, two[1].ID), 204, "")
	if has[bool](ann, "select is_instance_admin from auth.users where id = $1", dbtest.ID("other")) {
		t.Error("whoever is deactivated keeps the right over the installation")
	}
	ann.want("PATCH", accountOf("owner"), `{"active":false}`, 204, "") // there is a second owner
}

func TestInstanceAdministrators(t *testing.T) {
	ann, as, exec := administrators(t, "http_admin_admins")
	member := as("member")
	ann.want("PATCH", accountOf("member"), `{"is_instance_admin":true}`, 204, "")
	member.want("GET", administration+"/settings", "", 200, "")
	member.want("PATCH", accountOf("both"), `{"is_instance_admin":false}`, 204, "")
	ann.want("GET", administration+"/settings", "", 403, "forbidden")
	member.want("PATCH", accountOf("other"), `{"is_instance_admin":false}`, 204, "")
	member.want("PATCH", accountOf("member"), `{"is_instance_admin":false}`, 422, `"last"`)
	exec("update auth.users set is_instance_admin = true, deactivated_at = now() where id = $1", dbtest.ID("other")) // does not count
	member.want("PATCH", accountOf("member"), `{"is_instance_admin":false}`, 422, `"last"`)

	member.want("POST", accountOf("both")+"/end-sessions", "", 204, "")
	ann.want("GET", "/api/v1/me", "", 401, "")
	member.want("POST", accountOf("member")+"/end-sessions", "", 204, "")
	member.want("GET", "/api/v1/me", "", 200, "") // the session in use goes on

	member.want("POST", accountOf("admin")+"/reset-totp", "", 404, "not_found")
	exec("insert into auth.totp (user_id, secret_sealed, activated_at) values ($1, 'x', now())", dbtest.ID("admin"))
	exec("insert into auth.recovery_codes (user_id, code_hash) values ($1, 'x')", dbtest.ID("admin"))
	exec("insert into auth.throttles (key, hits, window_start) values ('codes:' || $1, 20, now())", dbtest.ID("admin"))
	member.want("POST", accountOf("admin")+"/reset-totp", "", 204, "")
	if left := has[int](ann, `select (select count(*) from auth.totp where user_id = $1) + (select count(*) from auth.recovery_codes where user_id = $1) + (select count(*) from auth.throttles where key = 'codes:' || $1)`, dbtest.ID("admin")); left != 0 {
		t.Errorf("%d rows of the second step are left", left)
	}
	if mails := has[int](ann, "select count(*) from river.river_job where args->>'mail' = 'second_step_off'"); mails != 1 {
		t.Errorf("%d mails", mails)
	}
	kinds := has[string](ann, "select string_agg(kind, ' ' order by id) from auth.security_events where actor_id <> user_id")
	if want := "made_admin admin_ended admin_ended signed_out_by_admin second_step_reset"; kinds != want {
		t.Errorf("written down: %s, want %s", kinds, want)
	}
}

// Two take the right from each other at the same moment. One of them must stay.
func TestAdministratorsAgainstEachOther(t *testing.T) {
	ann, as, exec := administrators(t, "http_admin_duel")
	member := as("member")
	exec("update auth.users set is_instance_admin = id in ($1, $2)", dbtest.ID("both"), dbtest.ID("member"))
	for n := range 30 {
		body := []string{`{"is_instance_admin":false}`, `{"active":false,"without_owner":["` + dbtest.One + `","` + dbtest.Two + `","` + dbtest.Three + `"]}`}[n%2]
		var codes [2]int
		together(func() { codes[0] = ann.send("PATCH", accountOf("member"), body).Code }, func() { codes[1] = member.send("PATCH", accountOf("both"), body).Code })
		if left := has[int](ann, "select count(*) from auth.users where is_instance_admin and deactivated_at is null"); left != 1 {
			t.Fatalf("%d administrators are left after %v", left, codes)
		}
		exec("update auth.users set is_instance_admin = true, deactivated_at = null where id in ($1, $2)", dbtest.ID("both"), dbtest.ID("member"))
		exec("update auth.sessions set ended_at = null")
	}
}

func together(all ...func()) {
	var wait sync.WaitGroup
	for _, one := range all {
		wait.Go(one)
	}
	wait.Wait()
}

// The last two owners go at the same moment: one leaves, the other is deactivated. The workspace keeps one of them.
func TestLastOwnersAtTheSameMoment(t *testing.T) {
	ann, as, exec := administrators(t, "http_admin_owners")
	owner := as("owner")
	done := map[string]int{}
	for range 30 {
		var left, off int
		together(func() { left = owner.send("POST", inside+dbtest.One+"/leave", "").Code }, func() { off = ann.send("PATCH", accountOf("owner2"), `{"active":false}`).Code })
		done[fmt.Sprint(left, off)]++
		if n := has[int](ann, "select count(*) from workspace_members m join auth.users u on u.id = m.user_id where workspace_id = $1 and role = 'owner' and removed_at is null and deactivated_at is null", dbtest.One); n != 1 {
			t.Fatalf("%d owners are left after %d and %d", n, left, off)
		}
		exec("update auth.users set deactivated_at = null where id = $1", dbtest.ID("owner2"))
		exec("update workspace_members set removed_at = null where user_id = $1", dbtest.ID("owner"))
	}
	t.Log(done)
}

func TestWorkspacesOfTheInstallation(t *testing.T) {
	ann, as, exec := administrators(t, "http_admin_workspaces")
	const path = administration + "/workspaces"
	type page struct {
		Items      []workspaceSummary
		NextCursor *string `json:"next_cursor"`
	}
	one := func(name string) workspaceSummary {
		t.Helper()
		found := getting[page](ann, path+"?q="+name).Items
		if len(found) != 1 {
			t.Fatalf("%d workspaces", len(found))
		}
		return found[0]
	}
	if all := getting[page](ann, path+"?limit=2"); len(all.Items) != 2 || all.NextCursor == nil || all.Items[0].Name != "One" || all.Items[1].Name != "Three" ||
		len(getting[page](ann, path+"?limit=2&cursor="+*all.NextCursor).Items) != 1 {
		t.Errorf("the pages: %+v", all)
	}
	if w := one("ONE"); w.People != int64(len(dbtest.People)+1) || w.Tasks == 0 || len(w.Owners) != 2 || len(w.Candidates) != 0 || w.DeletedAt != nil {
		t.Errorf("%+v", w)
	}

	// Restoring one.
	owner, member := as("owner"), as("member")
	ann.want("POST", path+"/"+dbtest.One+"/restore", "", 404, "not_found")
	owner.want("DELETE", inside+dbtest.One, `{"name":"One"}`, 204, "")
	if w := one("one"); w.DeletedAt == nil || !w.RestorableUntil.Equal(w.DeletedAt.AddDate(0, 0, 30)) {
		t.Errorf("%+v", w)
	}
	member.want("GET", inside+dbtest.One, "", 404, "not_found")
	ann.want("PUT", path+"/"+dbtest.One+"/owners/"+dbtest.ID("member"), "", 404, "not_found")
	ann.want("POST", path+"/"+dbtest.One+"/restore", "", 204, "")
	member.want("GET", inside+dbtest.One, "", 200, "")
	if log := owner.audit(dbtest.One, "kind=workspace.restored"); len(log.Items) != 1 || log.Items[0].Actor.ID.String() != dbtest.ID("both") {
		t.Errorf("the audit log: %+v", log)
	}
	exec("alter table workspaces disable trigger user")
	exec("update workspaces set deleted_at = now() - interval '31 days' where id = $1", dbtest.Three)
	exec("alter table workspaces enable trigger user")
	ann.want("POST", path+"/"+dbtest.Three+"/restore", "", 404, "not_found")

	// An owner for one that has none.
	ann.want("PUT", path+"/"+dbtest.One+"/owners/"+dbtest.ID("member"), "", 422, `"has_owner"`)
	exec("update auth.users set deactivated_at = now() where id = any ($1)", []string{dbtest.ID("owner"), dbtest.ID("owner2"), dbtest.ID("admin2")})
	if w := one("one"); len(w.Candidates) != len(dbtest.People)+1-3 || w.Candidates[0].Role != "admin" || w.Owners[0].Active {
		t.Errorf("%+v", w)
	}
	for _, who := range []string{"gone", "other", "admin2", "nobody"} { // has left, never was there, is deactivated, does not exist
		ann.want("PUT", path+"/"+dbtest.One+"/owners/"+dbtest.ID(who), "", 404, "not_found")
	}
	ann.want("PUT", path+"/"+dbtest.One+"/owners/"+dbtest.ID("auditor"), "", 204, "")
	if role := has[string](ann, "select role || coalesce(role_id::text, '') from workspace_members where workspace_id = $1 and user_id = $2", dbtest.One, dbtest.ID("auditor")); role != "owner" {
		t.Errorf("the role is %s", role)
	}
	mails := has[string](ann, "select string_agg(u.name, ' ' order by u.name) from river.river_job j join auth.users u on u.id::text = j.args->>'id' where args->>'mail' = 'owner_named' and args->>'owner' = $1 and args->>'workspace' = $2", dbtest.ID("auditor"), dbtest.One)
	if mails != "admin auditor owner owner2" { // also the owners who may come back. Otherwise one could be pushed out in silence
		t.Errorf("mails go to %s", mails)
	}
	ann.want("GET", administration+"/security-events?limit=1", "", 200, `"kind":"owner_named"`)
	if log := as("auditor").audit(dbtest.One, "kind=member.role_changed"); len(log.Items) != 1 || !strings.Contains(string(log.Items[0].Data), `"owner"`) || log.Items[0].Actor.ID.String() != dbtest.ID("both") {
		t.Errorf("the audit log: %+v", log)
	}
	ann.want("PUT", path+"/"+dbtest.One+"/owners/"+dbtest.ID("member"), "", 422, `"has_owner"`)
}

func TestJobsOfTheInstallation(t *testing.T) {
	ann, _, exec := administrators(t, "http_admin_jobs")
	const path = administration + "/jobs"
	type page struct {
		Items      []jobItem
		NextCursor *string `json:"next_cursor"`
	}
	exec(`insert into river.river_job (kind, queue, state, attempt, max_attempts, args, scheduled_at, finalized_at, errors, metadata) values
		('send_mail', 'now', 'cancelled', 1, 25, '{"mail":"reset_password","id":"0198f3c1-0000-7000-8000-000000000001"}', now(), now(), array['{"at":"2027-01-01T00:00:00Z","attempt":1,"error":"JobCancelError: mail.example.com:465 refuses the password (535)","trace":""}'::jsonb], '{"outcome":"refused"}'),
		('send_mail', 'now', 'retryable', 1, 25, '{"mail":"test"}', now() + interval '1 hour', null, null, '{}'),
		('clean_up', 'default', 'completed', 1, 3, '{}', now(), now(), null, '{}'),
		('clean_up', 'default', 'discarded', 3, 3, '{}', now(), now(), null, '{}'),
		('clean_up', 'default', 'running', 1, 3, '{}', now(), null, null, '{}')`)
	failed := getting[page](ann, path).Items
	if len(failed) != 2 || failed[1].Fault != "mail.example.com:465 refuses the password (535)" || failed[1].Mail != "reset_password" || failed[0].Kind != "clean_up" || failed[0].Fault != "" {
		t.Fatalf("%+v", failed)
	}
	if a := ann.want("GET", path, "", 200, ""); strings.Contains(a.Body.String(), "0198f3c1") {
		t.Errorf("it shows what a job is about: %s", a.Body)
	}
	if found := getting[page](ann, path+"?kind=send_mail").Items; len(found) != 1 {
		t.Errorf("of one kind: %+v", found)
	}
	waiting := getting[page](ann, path+"?state=waiting&limit=1")
	if len(waiting.Items) != 1 || waiting.Items[0].State != "running" || waiting.NextCursor == nil || len(getting[page](ann, path+"?state=waiting&limit=1&cursor="+*waiting.NextCursor).Items) != 1 {
		t.Errorf("waiting: %+v", waiting)
	}
	retry := func(id int64, status int) { ann.want("POST", fmt.Sprintf("%s/%d/retry", path, id), "", status, "") }
	retry(failed[1].ID, 204)
	if is := has[string](ann, "select concat_ws(' ', state, scheduled_at <= now(), finalized_at is null, metadata->>'outcome' is null) from river.river_job where id = $1", failed[1].ID); is != "available t t t" {
		t.Errorf("after the retry: %s", is)
	}
	retry(waiting.Items[0].ID, 404) // runs at this moment
	retry(failed[1].ID+1000, 404)
	retry(has[int64](ann, "select id from river.river_job where state = 'completed'"), 404) // a mail would go out twice
	ann.want("POST", administration+"/test-mail", "", 409, `"conflict"`)
	ann.s.Mails = true
	ann.want("POST", administration+"/test-mail", "", 204, "")
	if to := has[string](ann, "select args->>'id' from river.river_job where args->>'mail' = $1 and state = 'available'", mail.Test); to != dbtest.ID("both") {
		t.Errorf("the mail goes to %s", to)
	}
}

func TestSecurityLog(t *testing.T) {
	ann, _, exec := administrators(t, "http_admin_log")
	const path = administration + "/security-events"
	type page struct {
		Items      []securityEntry
		NextCursor *string `json:"next_cursor"`
	}
	exec("insert into auth.security_events (id, created_at, kind, user_id, actor_id) select uuidv7(-make_interval(days => n)), now() - make_interval(days => n), 'sign_in', $1, $1 from generate_series(1, 20) n", dbtest.ID("member"))
	exec("insert into auth.security_events (kind, ip, user_agent) values ('sign_in_failed', '192.0.2.9', 'Mozilla/5.0 (X11; Linux x86_64; rv:148.0) Gecko/20100101 Firefox/148.0')")
	ann.want("PATCH", accountOf("member"), `{"active":false}`, 204, "")
	all := getting[page](ann, path+"?limit=3")
	if e := all.Items[0]; e.Kind != "deactivated" || e.Person.Name != "member" || e.Actor == nil || e.Actor.Name != "Ann" || e.IP == "" || e.Device != "Firefox on Windows" {
		t.Errorf("%+v", e)
	}
	if e := all.Items[1]; e.Kind != "sign_in_failed" || e.Person != nil || e.Actor != nil || e.Device != "Firefox on Linux" || e.IP != "192.0.2.9" {
		t.Errorf("%+v", e)
	}
	if e := all.Items[2]; e.Kind != "sign_in" || e.Person.Name != "Ann" || e.Actor != nil || all.NextCursor == nil {
		t.Errorf("%+v", e)
	}
	of := path + "?person=" + dbtest.ID("member")
	if n := len(getting[page](ann, of).Items); n != 21 {
		t.Errorf("%d entries of one person", n)
	}
	day := func(n int) string {
		return time.Now().Add(-time.Duration(n)*24*time.Hour - time.Hour).UTC().Format(time.RFC3339)
	}
	between := getting[page](ann, of+"&limit=3&since="+day(10)+"&until="+day(5))
	if len(between.Items) != 3 || between.NextCursor == nil || len(getting[page](ann, of+"&limit=3&since="+day(10)+"&until="+day(5)+"&cursor="+*between.NextCursor).Items) != 2 {
		t.Errorf("between two days: %+v", between)
	}
	ann.want("GET", path+"?person=x", "", 422, `"person"`)
}

func TestStatusAnswer(t *testing.T) {
	ann, _, _ := administrators(t, "http_admin_status")
	ann.want("GET", administration+"/status", "", 200, `"items":[]`)
	ann.s.Status = func(context.Context) []PartState {
		return []PartState{{What: "mail", State: "wrong", Problem: "failing", Detail: "x"}}
	}
	ann.want("GET", administration+"/status", "", 200, `"what":"mail","state":"wrong","problem":"failing","detail":"x","at":null`)
}

// Without passwords, somebody must be able to come in through a provider.
func TestLastProvider(t *testing.T) {
	ann, _, exec := administrators(t, "http_admin_provider")
	provider := func(who string) string { return administration + "/providers/" + dbtest.ID(who) }
	for _, who := range []string{"member", "member2"} {
		exec("insert into auth.identity_providers (id, name, issuer, client_id, client_secret_sealed, enabled) values ($1, $2, 'https://' || $2 || '.test', 'x', 'x', true)", dbtest.ID(who), who)
	}
	ann.want("PATCH", administration+"/settings", `{"password_sign_in":false}`, 204, "")
	ann.want("PATCH", provider("member"), `{"enabled":false}`, 204, "")
	ann.want("PATCH", provider("member2"), `{"enabled":false}`, 422, `"last_provider"`)
	ann.want("DELETE", provider("member2"), "", 422, `"last_provider"`)
	ann.want("PATCH", provider("member2"), `{"name":"New"}`, 204, "")
	ann.want("DELETE", provider("member"), "", 204, "")
	ann.want("PATCH", administration+"/settings", `{"password_sign_in":true}`, 204, "")
	ann.want("DELETE", provider("member2"), "", 204, "")
}

// An app turns its code into a session while the account is deactivated. Neither may wait for the other in a circle.
func TestAppAgainstDeactivation(t *testing.T) {
	ann, _, exec := administrators(t, "http_admin_app")
	apps, err := identity.NewApps(ann.s.DB, dbtest.Key)
	if err != nil {
		t.Fatal(err)
	}
	secret, member := sha256.Sum256([]byte("verifier")), dbtest.ID("member")
	code, err := apps.Allow(t.Context(), uuid.MustParse(member), false, identity.AppRequest{RedirectURI: "taskpro://auth", Challenge: base64.RawURLEncoding.EncodeToString(secret[:]), Device: "x"})
	if err != nil {
		t.Fatal(err)
	}
	exec("insert into auth.sessions (user_id, kind, token_hash, token_expires_at, expires_at) values ($1, 'web', 'held', now() + interval '1 day', now() + interval '1 day')", member)
	held, release := make(chan struct{}), make(chan struct{})
	var status int
	var fault error
	together(func() { // holds the deactivation between the person and the codes
		_ = ann.s.DB.Auth(t.Context(), func(tx *db.Tx) error {
			_, err := tx.Exec(t.Context(), "select 1 from auth.sessions where token_hash = 'held' for update")
			close(held)
			<-release
			return err
		})
	}, func() { <-held; status = ann.send("PATCH", accountOf("member"), `{"active":false}`).Code }, func() {
		<-held
		time.Sleep(300 * time.Millisecond)
		_, fault = apps.Exchange(t.Context(), code, "verifier", "taskpro://auth")
	}, func() { <-held; time.Sleep(600 * time.Millisecond); close(release) })
	if status != 204 || !errors.Is(fault, identity.ErrRefused) {
		t.Errorf("deactivated with %d, and the app got %v", status, fault)
	}
}
