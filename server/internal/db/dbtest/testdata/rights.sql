-- Something of everything in each project of all workspaces. The people, roles and projects come from world.go.
-- Ids are made from names: t.id('t' || project) is the first task, 'u' the second, 's' the open status, 'd' the done one,
-- 'c' the comment, 'f' the file, 'h' the webhook.
insert into task_types (id, workspace_id, name, icon, color, position, is_default) select t.id('type ' || slug), id, 'Task', 'check', 'blue', 1, true from workspaces;
insert into labels (id, workspace_id, name, color) select t.id('used ' || slug), id, 'red', 'red' from workspaces union all select t.id('unused ' || slug), id, 'unused', 'blue' from workspaces;
insert into custom_fields (id, workspace_id, name, kind) select t.id('field ' || slug), id, 'F', 'text' from workspaces union all select t.id('spare field ' || slug), id, 'G', 'text' from workspaces;
insert into roles (id, workspace_id, scope, name, permissions) select t.id('role spare'), id, 'workspace', 'spare', array['workspace.read'] from workspaces where slug = 'one';   -- nobody has it

create view t.p as select p.*, w.slug, p.created_by as by, row_number() over (partition by p.workspace_id order by p.name) as n
  from projects p join workspaces w on w.id = p.workspace_id;
insert into statuses (id, workspace_id, project_id, name, category, color, position)
  select t.id('s' || name), workspace_id, id, 'Open', 'todo', 'gray', 1 from t.p union all select t.id('d' || name), workspace_id, id, 'Done', 'done', 'green', 2 from t.p;
insert into tasks (id, workspace_id, project_id, number, type_id, status_id, title, rank, created_by)
  select t.id('t' || name), workspace_id, id, 1, t.id('type ' || slug), t.id('s' || name), 'secret plan ' || name, 'V', by from t.p
  union all select t.id('u' || name), workspace_id, id, 2, t.id('type ' || slug), t.id('s' || name), 'second', 'W', by from t.p;
insert into comments (id, workspace_id, project_id, task_id, author_id, body) select t.id('c' || name), workspace_id, id, t.id('t' || name), by, 'secret word' from t.p;
insert into files (id, workspace_id, project_id, task_id, uploaded_by, name, content_type, size_bytes, sha256, storage_key)
  select t.id('f' || name), workspace_id, id, t.id('t' || name), by, 'a.txt', 'text/plain', 1, sha256('a'), 'f' || name from t.p;
insert into task_labels (workspace_id, project_id, task_id, label_id) select workspace_id, id, t.id('t' || name), t.id('used ' || slug) from t.p;
insert into task_watchers (workspace_id, project_id, task_id, user_id) select workspace_id, id, t.id('t' || name), by from t.p;
insert into task_watchers (workspace_id, project_id, task_id, user_id) select workspace_id, id, t.id('t' || name), t.id('both') from t.p where name in ('open', 'arch', 'theirs');
insert into task_aliases (workspace_id, alias, project_id, task_id) select workspace_id, 'OLD-' || n, id, t.id('t' || name) from t.p;
insert into project_fields (workspace_id, project_id, field_id, position) select workspace_id, id, t.id('field ' || slug), 1 from t.p;
insert into task_links (workspace_id, from_project_id, from_task_id, to_project_id, to_task_id, kind, created_by)
  select workspace_id, id, t.id('t' || name), id, t.id('u' || name), 'blocks', by from t.p
  union all select workspace_id, id, t.id('topen'), t.id('priv'), t.id('tpriv'), 'relates', by from t.p where name = 'open';   -- between two projects
insert into views (id, workspace_id, project_id, owner_id, name, layout, query, shared) select t.id('shared ' || name), workspace_id, id, by, 'v', 'list', jsonb_build_object('filter', jsonb_build_array(jsonb_build_object('field', 'project', 'op', 'in', 'values', jsonb_build_array(id)))), true from t.p;
insert into views (id, workspace_id, project_id, owner_id, name, layout, query) select t.id('private ' || name), workspace_id, id, by, 'private', 'list', jsonb_build_object('filter', jsonb_build_array(jsonb_build_object('field', 'project', 'op', 'in', 'values', jsonb_build_array(id)))) from t.p;
insert into webhooks (id, workspace_id, project_id, url, secret_sealed, event_kinds, created_by) select t.id('h' || name), workspace_id, id, 'https://x.test', 'old', array['a'], by from t.p;
insert into webhook_deliveries (workspace_id, webhook_id, event_seq, state) select workspace_id, t.id('h' || name), 1, 'failed' from t.p;
insert into notifications (id, workspace_id, user_id, kind, project_id, task_id, dedupe_key) select t.id('n' || name), workspace_id, by, 'assigned', id, t.id('t' || name), 'n' || name from t.p;
insert into events (workspace_id, seq, kind, audience, project_id, task_id, actor_id, via) select workspace_id, n, 'task.created', 'project', id, t.id('t' || name), by, 'web' from t.p;
insert into events (workspace_id, seq, kind, audience, project_id, task_id, actor_id, via, data)   -- each end names the other
  select workspace_id, 54, 'task.linked', 'project', id, t.id('topen'), by, 'web', jsonb_build_object('other_task_id', t.id('tpriv')) from t.p where name = 'open'
  union all select workspace_id, 55, 'task.linked', 'project', id, t.id('tpriv'), by, 'web', jsonb_build_object('other_task_id', t.id('topen')) from t.p where name = 'priv';

create view t.w as select w.id, w.slug, m.user_id as owner from workspaces w join workspace_members m on m.workspace_id = w.id and m.user_id in (t.id('owner'), t.id('other'));
insert into events (workspace_id, seq, kind, audience, is_audit, person_id, actor_id, via)
  select id, 50, 'invitation.created', 'admins', true, null::uuid, owner, 'web' from t.w union all select id, 51, 'member.joined', 'members', true, null, owner, 'web' from t.w
  union all select id, 52, 'access.changed', 'person', false, owner, owner, 'web' from t.w union all select id, 53, 'label.created', 'workspace', false, null, owner, 'web' from t.w;
insert into invitations (id, workspace_id, email, role, invited_by, expires_at)
  select t.id('invitation ' || slug), id, 'new@x.test', case slug when 'one' then 'admin' else 'member' end, case slug when 'one' then t.id('admin2') else owner end, now() from t.w;
insert into views (workspace_id, owner_id, name, layout, query) select id, owner, 'private', 'list', '{}'::jsonb from t.w
  union all select id, t.id('newcomer'), 'from before', 'list', '{}'::jsonb from t.w where slug = 'one';   -- made when this person could still save views
insert into invitations (id, workspace_id, email, role, project_id, project_role, invited_by, expires_at)
  select t.id('invitation ' || name), workspace_id, name || '@x.test', 'guest', id, 'manager', by, now() from t.p;
insert into imports (id, workspace_id, source, state, created_by) select t.id('import ' || slug), id, 'csv', 'draft', owner from t.w;
insert into import_items (import_id, workspace_id, kind, source_id) select t.id('import ' || slug), id, 'task', '1' from t.w;
insert into files (id, workspace_id, uploaded_by, name, content_type, size_bytes, sha256, storage_key)
  select t.id('loose ' || slug), id, owner, 'b.txt', 'text/plain', 1, sha256('b'), 'loose ' || slug from t.w;
insert into webhooks (id, workspace_id, url, secret_sealed, event_kinds, created_by) select t.id('hook ' || slug), id, 'https://x.test', 'old', array['a'], owner from t.w;
insert into exports (workspace_id, user_id, kind, state, expires_at) select id, owner, 'workspace', 'finished', now() from t.w;
insert into notification_settings (workspace_id, user_id, settings) select id, owner, '{}' from t.w;
insert into idempotency_keys (user_id, key, request_hash) select owner, 'key-' || slug || '-12345678', 'x' from t.w;
