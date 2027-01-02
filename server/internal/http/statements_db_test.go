package http

import (
	"fmt"
	"strings"
	"testing"

	"github.com/prometheus/client_golang/prometheus"

	"github.com/KevinPanchal2444/taskpro/server/internal/db/dbtest"
)

// statements is how many statements this process has sent to a database so far.
func statements(t *testing.T) (n uint64) {
	t.Helper()
	all, err := prometheus.DefaultGatherer.Gather()
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range all {
		if m.GetName() == "taskpro_db_query_seconds" {
			for _, one := range m.GetMetric() {
				n += one.GetHistogram().GetSampleCount()
			}
		}
	}
	return n
}

// An endpoint that reads sends the same number of statements for 10 rows as for 200. Otherwise somebody has put a query
// into a loop, which nobody notices as long as there is little data. Not beside other tests, whose statements would count.
func TestStatementsDoNotGrowWithRows(t *testing.T) {
	as, conn := world(t, "http_statements")
	owner := as("owner")
	names := strings.NewReplacer("{workspace_id}", dbtest.One, "PROJECT", dbtest.ID("open"), "TASK", dbtest.ID("topen"))
	// Reading endpoints with a request that answers with as many rows as there are. "" does not depend on rows.
	asked := map[string]string{
		"GET /.well-known/taskpro":            "",
		"GET /api/v1/setup":                   "",
		"GET /api/v1/me":                      "GET /api/v1/me",
		"GET /api/v1/me/sessions":             "GET /api/v1/me/sessions",
		"GET " + inWorkspace:                  "",
		"GET /api/v1/me/security-events":      "GET /api/v1/me/security-events?limit=200",
		"GET /api/v1/me/totp":                 "",
		"GET /api/v1/me/tokens":               "GET /api/v1/me/tokens",
		"GET /api/v1/me/identities":           "GET /api/v1/me/identities",
		"GET /api/v1/me/delete":               "GET /api/v1/me/delete",
		"GET /api/v1/me/exports":              "GET /api/v1/me/exports",
		"GET /api/v1/me/exports/{id}/content": "",
		"GET /api/v1/admin/providers":         "", // one statement, and nobody here looks after the installation
		"GET /api/v1/auth/oidc/callback":      "",
		"GET /api/v1/admin/settings":          "",
		"GET /api/v1/admin/people":            "GET /api/v1/admin/people?limit=200",
		"GET /api/v1/admin/workspaces":        "GET /api/v1/admin/workspaces?limit=200",
		"GET /api/v1/admin/jobs":              "GET /api/v1/admin/jobs?limit=200",
		"GET /api/v1/admin/security-events":   "GET /api/v1/admin/security-events?limit=200",
		"GET /api/v1/admin/status":            "",
	}
	for path, request := range map[string]string{
		"GET /audit":                    "GET /audit?limit=200",
		"GET /changes":                  "GET /changes?since=100",
		"GET /files/{id}/content":       "",
		"GET /files/{id}/thumbnail":     "",
		"GET /invitations":              "GET /invitations?limit=200",
		"GET /labels":                   "GET /labels",
		"GET /notifications":            "GET /notifications?limit=200",
		"GET /notifications/count":      "",
		"GET /notification-settings":    "",
		"GET /members":                  "GET /members?limit=200",
		"GET /members/{user_id}/access": "GET /members/" + dbtest.ID("member") + "/access?limit=200",
		"GET /roles":                    "GET /roles",
		"GET /people":                   "GET /people?limit=200",
		"GET /people/{user_id}/avatar":  "",
		"GET /projects":                 "GET /projects?limit=200",
		"GET /projects/private":         "GET /projects/private?limit=200",
		"GET /projects/{id}":            "GET /projects/PROJECT",
		"GET /projects/{id}/bin":        "GET /projects/PROJECT/bin?limit=200",
		"GET /projects/{id}/members":    "GET /projects/PROJECT/members?limit=200",
		"GET /search":                   "GET /search?q=task",
		"GET /task-keys/{key}":          "",
		"GET /task-types":               "GET /task-types",
		"GET /tasks/{id}":               "GET /tasks/TASK",
		"GET /tasks/{id}/comments":      "GET /tasks/TASK/comments?limit=200",
		"GET /tasks/{id}/history":       "GET /tasks/TASK/history?limit=200",
		"GET /fields":                   "GET /fields",
		"GET /exports":                  "GET /exports",
		"GET /exports/{id}/content":     "",
		"GET /imports":                  "GET /imports",
		"GET /imports/{id}":             "",
		"GET /imports/{id}/problems":    "GET /imports/" + dbtest.ID("import one") + "/problems",
		"GET /stream":                   "", // it goes on for half an hour
		"GET /views":                    "GET /views",
		"GET /webhooks":                 "GET /webhooks",
		"GET /webhooks/{id}/deliveries": "GET /webhooks/" + dbtest.ID("hook 1") + "/deliveries",
		"POST /tasks/board":             `POST /tasks/board {"project_id":"PROJECT"}`,
		"POST /tasks/query":             `POST /tasks/query {"limit":200}`, // the number of all is one statement more, and only when they do not fit on the page
		"POST /tasks/read":              `POST /tasks/read {"ids":[IDS]}`,
		"POST /tasks/transfer/preview":  `POST /tasks/transfer/preview {"project_id":"` + dbtest.ID("look") + `","task_ids":[IDS]}`,
	} {
		method, path, _ := strings.Cut(path, " ")
		if request != "" {
			request = strings.Replace(request, " ", " "+inWorkspace, 1)
		}
		asked[method+" "+inWorkspace+path] = request
	}
	for path, item := range owner.s.api.OpenAPI().Paths {
		for method, there := range map[string]bool{"GET": item.Get != nil, "POST": item.Post != nil && strings.Contains(path, "/tasks/") && owner.s.withoutEvent["POST "+path] == "it only reads"} {
			if _, known := asked[method+" "+path]; there && !known {
				t.Errorf("%s %s reads, but this test does not ask it", method, path)
			}
		}
	}

	add := func(from, to int) {
		t.Helper()
		for _, sql := range []string{
			`insert into auth.users (id, email, name) select t.id('more ' || n), 'more' || n || '@x.test', 'More ' || n from N`,
			`insert into auth.sessions (user_id, kind, token_hash, token_expires_at, expires_at) select t.id('owner'), 'web', sha256(n::text::bytea), now() + interval '1 day', now() + interval '1 day' from N`,
			`insert into auth.identity_providers (id, name, issuer, client_id, client_secret_sealed, enabled) select t.id('provider ' || n), 'Provider ' || n, 'https://' || n || '.x.test', 'x', 'x', true from N`,
			`insert into auth.user_identities (provider_id, subject, user_id) select t.id('provider ' || n), 'x', t.id('owner') from N`,
			`insert into auth.security_events (kind, user_id, actor_id) select 'sign_in', t.id('owner'), t.id('owner') from N`,
			`insert into river.river_job (kind, state, max_attempts, finalized_at, args) select 'clean_up', 'discarded', 3, now(), '{}' from N`,
			`insert into workspaces (id, name, slug) select t.id('space ' || n), 'Space ' || n, 'space-' || n from N`,
			`insert into workspace_members (workspace_id, user_id, role) select t.id('space ' || n), t.id('owner'), 'owner' from N`,
			`insert into workspace_members (workspace_id, user_id, role) select t.id('one'), t.id('more ' || n), 'member' from N`,
			`insert into roles (id, workspace_id, scope, name, permissions) select t.id('own role ' || n), t.id('one'), 'project', 'More ' || n, '{project.read}' from N`,
			`insert into invitations (workspace_id, email, role, invited_by, expires_at) select t.id('one'), 'asked' || n || '@x.test', 'member', t.id('more ' || n), now() + interval '1 day' from N`,
			`insert into imports (workspace_id, source, created_by) select t.id('one'), 'csv', t.id('owner') from N`,
			`insert into exports (workspace_id, user_id, kind) select t.id('one'), t.id('owner'), 'workspace' from N`,
			`insert into exports (user_id, kind) select t.id('owner'), 'personal' from N`,
			`insert into import_items (import_id, workspace_id, kind, source_id, problem) select t.id('import one'), t.id('one'), 'task', 'more ' || n, '[{"code":"cut"}]' from N`,
			`insert into views (workspace_id, owner_id, name, layout, query, shared) select t.id('one'), t.id('member'), 'More ' || n, 'list', '{}', true from N`,
			`insert into auth.api_tokens (user_id, workspace_id, name, token_hash, scopes, expires_at) select t.id('owner'), t.id('one'), 'More ' || n, sha256(('token ' || n)::bytea), '{read}', now() + interval '1 day' from N`,
			`insert into webhooks (id, workspace_id, url, secret_sealed, event_kinds, created_by) select t.id('hook ' || n), t.id('one'), 'https://x.test', 'x', '{task.created}', t.id('owner') from N`,
			`insert into webhook_deliveries (workspace_id, webhook_id, event_seq, event_kind, state) select t.id('one'), t.id('hook 1'), n, 'task.created', 'sent' from N`,
			`insert into labels (id, workspace_id, name, color) select t.id('label ' || n), t.id('one'), 'More ' || n, 'red' from N`,
			`insert into custom_fields (id, workspace_id, name, kind) select t.id('field ' || n), t.id('one'), 'More ' || n, 'text' from N`,
			`insert into task_types (id, workspace_id, name, icon, color, position) select t.id('type ' || n), t.id('one'), 'More ' || n, 'check', 'red', n from N`,
			`insert into projects (id, workspace_id, key, name, visibility, created_by) select t.id(kind || n), t.id('one'), upper(left(kind, 1)) || n, kind || n, kind, t.id('more ' || n) from N, unnest(array['workspace', 'private']) kind`,
			`insert into project_members (workspace_id, project_id, user_id, role) select t.id('one'), t.id('open'), t.id('more ' || n), 'contributor' from N`,
			`insert into statuses (id, workspace_id, project_id, name, category, color, position) select t.id('status ' || n), t.id('one'), t.id('open'), 'More ' || n, 'todo', 'red', n from N`,
			// Every task has another author, assignee, type and status, a label, a comment and a parent or a child.
			`insert into tasks (id, workspace_id, project_id, number, type_id, status_id, title, rank, created_by, assignee_id, deleted_at, deleted_by, parent_id)
				select t.id(kind || n), t.id('one'), t.id('open'), 1000 * place + n, t.id('type ' || n), t.id('status ' || n), kind || n, 'X' || lpad(n::text, 4, '0') || '1', t.id('more ' || n), t.id('more ' || n),
					case when kind = 'gone ' then now() end, case when kind = 'gone ' then t.id('more ' || n) end, case when kind = 'child ' then t.id('topen') end
				from N, unnest(array['task ', 'child ', 'gone ']) with ordinality k (kind, place)`,
			`insert into task_labels (workspace_id, project_id, task_id, label_id) select t.id('one'), t.id('open'), task, t.id('label ' || n) from N, unnest(array[t.id('task ' || n), t.id('topen')]) task`,
			`insert into project_fields (workspace_id, project_id, field_id, position) select t.id('one'), t.id('open'), t.id('field ' || n), n from N`,
			`insert into task_links (workspace_id, from_project_id, from_task_id, to_project_id, to_task_id, kind, created_by) select t.id('one'), t.id('open'), t.id('task ' || n), t.id('open'), t.id('topen'), 'blocks', t.id('owner') from N`,
			`update tasks set custom = jsonb_build_object(t.id('field one'), 'x') where project_id = t.id('open')`,
			`insert into comments (workspace_id, project_id, task_id, author_id, body) select t.id('one'), t.id('open'), task, t.id('more ' || n), 'Text' from N, unnest(array[t.id('task ' || n), t.id('topen')]) task`,
			`insert into files (workspace_id, project_id, task_id, uploaded_by, name, content_type, size_bytes, sha256, storage_key) select t.id('one'), t.id('open'), t.id('topen'), t.id('more ' || n), 'x', 'text/plain', 1, sha256('x'), 'more ' || n from N`,
			`insert into task_watchers (workspace_id, project_id, task_id, user_id) select t.id('one'), t.id('open'), t.id('topen'), t.id('more ' || n) from N`,
			`insert into notifications (workspace_id, user_id, kind, project_id, task_id, actor_id, event_seq, dedupe_key) select t.id('one'), t.id('owner'), 'commented', t.id('open'), t.id('task ' || n), t.id('more ' || n), 100 + n, 'more ' || n from N`,
			`insert into events (workspace_id, seq, kind, audience, project_id, task_id, actor_id, via, subject_id, subject_version, data)
				select t.id('one'), 100 + n, 'task.updated', 'project', t.id('open'), t.id('topen'), t.id('more ' || n), 'web', t.id('topen'), 2, '{"changes":{"priority":[1,2]}}' from N`,
			`insert into events (workspace_id, seq, kind, audience, is_audit, project_id, person_id, actor_id, via, ip, data)
				select t.id('one'), 1000 + n, 'project.member_added', 'project', true, t.id('workspace' || n), t.id('more ' || n), t.id('owner'), 'web', '192.0.2.1', '{"role":"viewer"}' from N`,
			`update workspace_counters set last_seq = 100 + (select max(n) from N) where workspace_id = t.id('one')`,
		} {
			if _, err := conn.Exec(t.Context(), strings.ReplaceAll(sql, "from N", fmt.Sprintf("from generate_series(%d, %d) n", from, to))); err != nil {
				t.Fatalf("%v\n%s", err, sql)
			}
		}
	}
	type measured struct {
		statements uint64
		size       int
	}
	look := func(rows int) map[string]measured {
		t.Helper()
		var ids []string
		for n := 1; n <= rows; n++ {
			ids = append(ids, `"`+dbtest.ID(fmt.Sprint("task ", n))+`"`)
		}
		all := map[string]measured{}
		for endpoint, request := range asked {
			if request == "" {
				continue
			}
			parts := strings.SplitN(names.Replace(strings.Replace(request, "IDS", strings.Join(ids, ","), 1)), " ", 3)
			if len(parts) < 3 {
				parts = append(parts, "")
			}
			before := statements(t)
			who := owner
			if strings.HasPrefix(parts[1], administration) {
				who = as("other")
			}
			answer := who.want(parts[0], parts[1], parts[2], 200, "")
			all[endpoint] = measured{statements(t) - before, answer.Body.Len()}
		}
		return all
	}
	add(1, 10)
	few := look(10)
	add(11, 200)
	many := look(200)
	for endpoint, a := range few {
		b := many[endpoint]
		if a.statements == 0 || b.size < 2*a.size {
			t.Errorf("%s was not measured: %d statements, %d and %d bytes", endpoint, a.statements, a.size, b.size)
		}
		if a.statements != b.statements {
			t.Errorf("%s sends %d statements for 10 rows and %d for 200", endpoint, a.statements, b.statements)
		}
	}
}
