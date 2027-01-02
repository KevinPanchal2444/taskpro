-- What people do with their exports. The database shows everybody only their own, and only as long as they may make such a one.

-- name: AddExport :one
insert into exports (workspace_id, user_id, kind, project_id) values (app.workspace_id(), app.user_id(), @kind, sqlc.narg(project)) returning id;

-- name: ExportUnderway :one
select exists (select from exports where workspace_id = app.workspace_id() and kind = @kind and project_id is not distinct from sqlc.narg(project) and state in ('waiting', 'running'));

-- name: Exports :many
select id, kind, project_id, state, problem, size_bytes, created_at, expires_at from exports
where workspace_id = app.workspace_id() and expires_at > now() order by id desc limit 50;

-- name: ExportToSend :one
select kind, storage_key::text as storage_key, created_at from exports
where id = @id and workspace_id = app.workspace_id() and state = 'finished' and storage_key is not null and expires_at > now();

-- The copy of one's own data belongs to no workspace.

-- name: AddCopy :one
insert into exports (user_id, kind) values (app.user_id(), 'personal') returning id;

-- name: CopyUnderway :one
select exists (select from exports where kind = 'personal' and state in ('waiting', 'running'));

-- name: Copies :many
select id, state, problem, size_bytes, created_at, expires_at from exports where kind = 'personal' and expires_at > now() order by id desc limit 50;

-- name: CopyToSend :one
select storage_key::text as storage_key, created_at from exports
where id = @id and kind = 'personal' and state = 'finished' and storage_key is not null and expires_at > now();

-- What the person has written in one workspace, as far as they can still see it. What an import brought was written by
-- somebody else.
-- name: OwnComments :many
select c.id, (p.key || '-' || t.number)::text as task, c.body, c.created_at, c.edited_at
from comments c join tasks t on t.id = c.task_id join projects p on p.id = t.project_id
where c.author_id = app.user_id() and c.external_author is null and c.id > @after and t.deleted_at is null and p.deleted_at is null order by c.id limit @most;

-- name: OwnTasks :many
select t.id, (p.key || '-' || t.number)::text as key, t.title, (t.created_by = app.user_id() and t.external_author is null)::bool as is_author,
  coalesce(t.assignee_id = app.user_id(), false)::bool as is_assignee, t.created_at, t.completed_at
from tasks t join projects p on p.id = t.project_id
where (t.created_by = app.user_id() and t.external_author is null or t.assignee_id = app.user_id()) and t.id > @after and t.deleted_at is null and p.deleted_at is null order by t.id limit @most;

-- name: OwnFiles :many
select f.id, (p.key || '-' || t.number)::text as task, f.name, f.content_type, f.size_bytes, f.created_at
from files f join tasks t on t.id = f.task_id join projects p on p.id = t.project_id
where f.uploaded_by = app.user_id() and f.id > @after and f.deleted_at is null and t.deleted_at is null and p.deleted_at is null order by f.id limit @most;

-- These are asked with the rights of taskpro_auth.

-- name: CopiedPerson :one
select u.id, u.email, u.name, u.locale, u.timezone, (u.avatar_key is not null)::bool as has_picture, u.is_instance_admin, u.created_at, (u.password_hash is not null)::bool as has_password,
  (select t.activated_at from auth.totp t where t.user_id = u.id) as second_step_since
from auth.users u where u.id = @id and u.deleted_at is null and u.deactivated_at is null;

-- name: CopiedProviders :many
select p.name, i.subject, i.created_at, i.last_used_at from auth.user_identities i join auth.identity_providers p on p.id = i.provider_id where i.user_id = @id order by i.created_at, p.id;

-- name: CopiedTokens :many
select t.id, t.workspace_id, t.name, t.scopes, t.created_at, t.expires_at, t.last_used_at, t.revoked_at from auth.api_tokens t where t.user_id = @id order by t.id;

-- name: CopiedSessions :many
select id, kind, ip, user_agent, device_name, created_at, last_seen_at, confirmed_at, expires_at, ended_at from auth.sessions where user_id = @id order by id;

-- Whoever has left a workspace does not learn what it is called now.
-- name: CopiedMemberships :many
select w.id, (case when m.removed_at is null and w.deleted_at is null then w.name else '' end)::text as name, m.role, (case when m.removed_at is null and w.deleted_at is null then coalesce(r.name, '') else '' end)::text as role_name,
  m.joined_at, m.removed_at, (m.removed_at is null and w.deleted_at is null)::bool as is_there
from workspace_members m join workspaces w on w.id = m.workspace_id left join roles r on r.workspace_id = m.workspace_id and r.id = m.role_id where m.user_id = @id order by w.id;

-- What an export contains, asked with the rights of the person. Each statement begins after what the last one gave.

-- name: ExportedWorkspace :one
select name, slug from workspaces where id = app.workspace_id();

-- name: ExportedPeople :many
select id, name, coalesce(email, '')::text as email from people order by id;

-- name: ExportedProjects :many
select p.id, p.key, p.name, p.description, p.visibility, p.default_role, p.archived_at,
  (select count(*) from tasks t where t.project_id = p.id and t.deleted_at is null) as tasks
from projects p where p.deleted_at is null and (sqlc.narg(project)::uuid is null or p.id = sqlc.narg(project)) order by p.key;

-- name: ExportedTasks :many
select t.id, p.key, t.number, t.type_id, t.status_id, t.parent_id, t.title, t.description, t.priority, t.assignee_id, t.start_date, t.due_date, t.rank, t.custom,
  t.created_by, t.external_author, t.created_at, t.updated_at, t.completed_at,
  array(select l.label_id from task_labels l where l.task_id = t.id order by l.label_id)::uuid[] as labels,
  array(select a.alias from task_aliases a where a.task_id = t.id order by a.alias)::text[] as old_keys
from tasks t join projects p on p.id = t.project_id
where t.id > @after and t.deleted_at is null and p.deleted_at is null and (sqlc.narg(project)::uuid is null or p.id = sqlc.narg(project)) order by t.id limit @most;

-- name: ExportedLinks :many
select l.from_task_id, l.kind, l.to_task_id, (p.key || '-' || t.number)::text as key
from task_links l join tasks t on t.id = l.to_task_id join projects p on p.id = t.project_id
where l.from_task_id = any(@tasks::uuid[]) and t.deleted_at is null and p.deleted_at is null order by l.id;

-- name: ExportedFilesOf :many
select id, task_id, comment_id, name, content_type, size_bytes, sha256, uploaded_by, created_at from files where task_id = any(@tasks::uuid[]) and deleted_at is null order by id;

-- name: ExportedComments :many
select c.id, c.task_id, c.author_id, c.external_author, c.body, c.created_at, c.edited_at
from comments c join tasks t on t.id = c.task_id join projects p on p.id = t.project_id
where (c.task_id, c.id) > (@after_task::uuid, @after::uuid) and t.deleted_at is null and p.deleted_at is null and (sqlc.narg(project)::uuid is null or p.id = sqlc.narg(project))
order by c.task_id, c.id limit @most;

-- name: ExportedFiles :many
select f.id, f.name, f.storage_key, f.size_bytes, f.created_at from files f join tasks t on t.id = f.task_id join projects p on p.id = t.project_id
where f.id > @after and f.deleted_at is null and t.deleted_at is null and p.deleted_at is null and (sqlc.narg(project)::uuid is null or p.id = sqlc.narg(project)) order by f.id limit @most;

-- name: SizeOfFiles :one
select coalesce(sum(f.size_bytes), 0)::bigint from files f join tasks t on t.id = f.task_id join projects p on p.id = t.project_id
where f.deleted_at is null and t.deleted_at is null and p.deleted_at is null and (sqlc.narg(project)::uuid is null or p.id = sqlc.narg(project));

-- name: ExportedAudit :many
select seq, created_at, kind, actor_id, via, project_id, task_id, person_id, subject_id, app.data_to_show(project_id, data)::jsonb as data from events
where workspace_id = app.workspace_id() and is_audit and seq > @after order by seq limit @most;

-- From here on it is the job that asks, with the rights of taskpro_worker.

-- name: StartExport :one
update exports set state = 'running', beat_at = now(), tries = tries + 1 where id = @id and state in ('waiting', 'running') returning coalesce(workspace_id, '00000000-0000-0000-0000-000000000000')::uuid as workspace_id, user_id, kind, project_id, tries;

-- name: BeatExport :execrows
update exports set beat_at = now() where id = @id and state = 'running' and tries = @tries;

-- name: EndExport :execrows
update exports set state = @state, problem = sqlc.narg(problem), storage_key = sqlc.narg(storage_key), size_bytes = sqlc.narg(size_bytes), expires_at = now() + interval '7 days'
where id = @id and state = 'running' and tries = @tries;

-- A newer export takes the place of the older ones like it, so that nobody fills the disk with them.
-- name: DropOlderExports :many
delete from exports e using exports n
where n.id = @id and e.workspace_id is not distinct from n.workspace_id and e.user_id = n.user_id and e.kind = n.kind and e.project_id is not distinct from n.project_id and e.id < n.id and e.state in ('finished', 'failed')
returning coalesce(e.storage_key, '')::text as storage_key;

-- An export whose server was killed begins anew, and waits for its turn as long as it must. After five tries it is given up, because it may be what brings the server down.
-- name: StalledExports :many
update exports set beat_at = null, state = case when tries >= 5 then 'failed' else state end, problem = case when tries >= 5 then 'stopped_often' end where id in (
  select e.id from exports e where e.state = 'running' and e.beat_at < now() - interval '5 minutes' for update skip locked)
returning id, state;

-- name: ExportsToForget :many
select id, coalesce(storage_key, '')::text as storage_key from exports where expires_at < sqlc.arg(now)::pg_catalog.timestamptz and state <> 'running' limit 100 for update skip locked;

-- name: ForgetExports :exec
delete from exports where id = any(@ids::uuid[]);
