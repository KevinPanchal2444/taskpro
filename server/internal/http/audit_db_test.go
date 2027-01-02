package http

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/KevinPanchal2444/taskpro/server/internal/db/dbtest"
)

type auditPage struct {
	Items      []auditEntry
	NextCursor string `json:"next_cursor"`
}

func (b *browser) audit(workspace, query string) (p auditPage) {
	b.Helper()
	if err := json.Unmarshal(b.want("GET", inside+workspace+"/audit?"+query, "", 200, "").Body.Bytes(), &p); err != nil {
		b.Fatal(err)
	}
	return p
}

// auditedElsewhere are the marked kinds that no endpoint of a workspace writes, and the test that does the action.
var auditedElsewhere = map[string]string{
	"member.joined": "TestAuditLogOfAnAccount", "token.created": "TestAuditLogOfAnAccount", "token.revoked": "TestAuditLogOfAnAccount",
	"task.purged":        "TestOneTaskIsPurged in the package jobs",
	"workspace.restored": "TestWorkspacesOfTheInstallation",
}

func TestAuditLogOfAnAccount(t *testing.T) {
	open, exec, _ := office(t, "http_audit_account")
	ann := open()
	exec("update auth.users set is_instance_admin = true where email = 'ann@example.com'")
	ann.signIn(annsPassword)
	var made struct{ ID string }
	if err := json.Unmarshal(ann.want("POST", "/api/v1/workspaces", `{"name":"New","slug":"new-one"}`, 200, "").Body.Bytes(), &made); err != nil {
		t.Fatal(err)
	}
	var list struct{ Items []struct{ ID string } }
	ann.want("POST", "/api/v1/me/tokens", fmt.Sprintf(`{"workspace_id":%q,"name":"Nightly list","scope":"read","days":30}`, made.ID), 200, "")
	if err := json.Unmarshal(ann.want("GET", "/api/v1/me/tokens", "", 200, "").Body.Bytes(), &list); err != nil || len(list.Items) != 1 {
		t.Fatal(list, err)
	}
	ann.want("DELETE", "/api/v1/me/tokens/"+list.Items[0].ID, "", 204, "")
	var got []string
	for _, e := range ann.audit(made.ID, "").Items {
		if e.Actor == nil || *e.Actor.Name != "Ann" || e.Address != ann.ip || e.Via != "web" {
			t.Errorf("%s: %s from %q via %s", e.Kind, *e.Actor.Name, e.Address, e.Via)
		}
		got = append(got, e.Kind)
	}
	if want := []string{"token.revoked", "token.created", "member.joined"}; !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestAuditLog(t *testing.T) {
	as, conn := world(t, "http_audit")
	if _, err := conn.Exec(t.Context(), `delete from events;
		insert into events (workspace_id, seq, created_at, kind, audience, is_audit, actor_id, person_id, project_id, via, ip, data) select t.id('one'), n, '2026-12-01T10:00Z'::timestamptz + n * interval '1 hour', kind, case when kind = 'label.created' then 'workspace' else 'admins' end, kind <> 'label.created', actor, person, project, via, ip, '{"role":"member"}'
		from (values (1, 'member.joined', t.id('member'), t.id('member'), null::uuid, 'web', '192.0.2.1'::inet), (2, 'label.created', t.id('member'), null, null, 'web', null), (3, 'project.created', t.id('pman'), null, t.id('priv'), 'app', '2001:db8::1'),
			(4, 'project.deleted', t.id('pman'), null, t.id('open'), 'token', null), (5, 'member.removed', t.id('owner'), t.id('gone'), null, 'web', null), (6, 'members.other', null, t.id('other'), null, 'system', null)) v (n, kind, actor, person, project, via, ip);
		insert into events (workspace_id, seq, kind, audience, is_audit, via) values (t.id('two'), 1, 'member.joined', 'members', true, 'web')`); err != nil {
		t.Fatal(err)
	}
	auditor := as("auditor")
	kinds := func(p auditPage) (text string) {
		for _, e := range p.Items {
			text += fmt.Sprint(e.Seq, " ")
		}
		return strings.TrimSpace(text)
	}
	for query, want := range map[string]string{
		"": "6 5 4 3 1", "kind=member": "5 1", "kind=member.removed": "5", "kind=nothing": "", "person=" + dbtest.ID("member"): "1", "person=" + dbtest.ID("gone"): "5",
		"person=" + dbtest.ID("pman") + "&kind=project": "4 3", "since=2026-12-01T13:00:00Z&until=2026-12-01T15:00:00Z": "4 3", "since=2026-12-01T14:00:00%2B01:00": "6 5 4 3",
	} {
		if got := kinds(auditor.audit(dbtest.One, query)); got != want {
			t.Errorf("%q: %q, want %q", query, got, want)
		}
	}
	all := auditor.audit(dbtest.One, "").Items
	// A private project has no name for somebody who cannot see it, and who is no longer there keeps theirs.
	if p := all[3].Project; p == nil || p.ID.String() != dbtest.ID("priv") || p.Name != nil || p.Key != nil {
		t.Errorf("the private project: %+v", p)
	}
	if p := all[2].Project; p == nil || p.Name == nil || *p.Name != "open" {
		t.Errorf("the open project: %+v", p)
	}
	if p := as("pman"); p.send("GET", inside+dbtest.One+"/audit", "").Code != 403 {
		t.Error("a member reads the audit log")
	}
	if e := all[1]; *e.Person.Name != "gone" || *e.Actor.Name != "owner" || e.Address != "" {
		t.Errorf("who has left: %+v %+v %q", e.Person, e.Actor, e.Address)
	}
	if e := all[0]; e.Actor != nil || e.Person == nil || e.Person.Name != nil {
		t.Errorf("by the server, about a stranger: %+v %+v", e.Actor, e.Person)
	}
	if all[3].Address != "2001:db8::1" || all[4].Address != "192.0.2.1" {
		t.Errorf("addresses: %q %q", all[3].Address, all[4].Address)
	}
	// Page by page nothing is missing and nothing comes twice, also while new entries are added.
	var pages []string
	for cursor := ""; ; {
		p := auditor.audit(dbtest.One, "limit=2&cursor="+cursor)
		pages = append(pages, kinds(p))
		if _, err := conn.Exec(t.Context(), "insert into events (workspace_id, seq, kind, audience, is_audit, via) values ($1, $2, 'x.y', 'admins', true, 'web')", dbtest.One, 100+len(pages)); err != nil {
			t.Fatal(err)
		}
		if cursor = p.NextCursor; cursor == "" {
			break
		}
	}
	if got := strings.Join(pages, ", "); got != "6 5, 4 3, 1" {
		t.Errorf("pages: %s", got)
	}
	for query, field := range map[string]string{"cursor=x": "cursor", "person=x": "person", "since=yesterday": "since", "limit=201": "limit"} {
		auditor.want("GET", inside+dbtest.One+"/audit?"+query, "", 422, `"field":"`+field+`"`)
	}
	// A request can read no address in any other way, and nobody else gets one from the function.
	for who, want := range map[string]string{"auditor": "192.0.2.1", "member": "", "other": ""} {
		if got := value[string](t, conn, `with who as materialized (select set_config('app.user_id', $1, false), set_config('app.workspace_id', $2, false)) select app.audit_address(1) from who`, dbtest.ID(who), dbtest.One); got != want {
			t.Errorf("the address for %s: %q, want %q", who, got, want)
		}
	}
}
