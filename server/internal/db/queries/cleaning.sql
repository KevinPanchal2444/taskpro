-- What the nightly job removes. The moment always comes from the server, so that tests can set it. Each query takes at
-- most 1,000 rows and answers how many it took, so that no lock is held for long.

-- Two that clean at once would wait for each other's rows. Whoever does not get the lock leaves the work to the other.
-- name: LockCleaning :one
select pg_try_advisory_xact_lock(hashtextextended('clean_up', 0));

-- An app is signed in for as long as it has a refresh token; its access token ends every few minutes.
-- name: DeleteSessions :execrows
delete from auth.sessions where id in (
  select s.id from auth.sessions s
  where least(s.ended_at, s.expires_at) < sqlc.arg(now)::pg_catalog.timestamptz - interval '30 days'
     or s.token_expires_at < sqlc.arg(now)::pg_catalog.timestamptz - interval '30 days'
        and not exists (select 1 from auth.refresh_tokens r where r.session_id = s.id and r.expires_at >= sqlc.arg(now)::pg_catalog.timestamptz - interval '30 days')
  limit 1000);

-- name: DeleteEmailTokens :execrows
delete from auth.email_tokens where id in (
  select t.id from auth.email_tokens t where least(t.used_at, t.expires_at) < sqlc.arg(now)::pg_catalog.timestamptz - interval '7 days' limit 1000);

-- name: DeleteAuthCodes :execrows
delete from auth.auth_codes where code_hash in (
  select c.code_hash from auth.auth_codes c where c.expires_at < sqlc.arg(now)::pg_catalog.timestamptz - interval '1 day' limit 1000);

-- name: DeleteThrottles :execrows
delete from auth.throttles where key in (
  select t.key from auth.throttles t where greatest(t.window_start, t.blocked_until) < sqlc.arg(now)::pg_catalog.timestamptz - interval '1 day' limit 1000);

-- Except that a password was stopped and no new one has come: WasPasswordStopped needs it. The oldest first, or the new
-- password could go before the stop that it ends.
-- name: DeleteSecurityEvents :execrows
delete from auth.security_events where id in (
  select e.id from auth.security_events e
  where e.created_at < sqlc.arg(now)::pg_catalog.timestamptz - coalesce((select security_log_days from auth.instance_settings), 365) * interval '1 day'
    and not (e.kind = 'password_stopped' and exists (select 1 from auth.users u where u.id = e.user_id and u.deleted_at is null) and not exists (
      select 1 from auth.security_events later where later.user_id = e.user_id and later.kind = 'password_reset' and later.created_at > e.created_at))
  order by e.created_at limit 1000);

-- Only audit entries have an address. The entry itself stays.
-- name: BlankAddresses :execrows
update events set ip = null where (workspace_id, seq) in (
  select e.workspace_id, e.seq from events e
  where e.is_audit and e.ip is not null
    and e.created_at < sqlc.arg(now)::pg_catalog.timestamptz - coalesce((select security_log_days from auth.instance_settings), 365) * interval '1 day' limit 1000);

-- The lock is for one that is sent again at this moment.
-- name: DeleteInvitations :execrows
delete from invitations where id in (
  select i.id from invitations i where i.accepted_at is null and least(i.expires_at, i.cancelled_at) < sqlc.arg(now)::pg_catalog.timestamptz - interval '90 days'
  limit 1000 for update skip locked);

-- name: DeleteIdempotencyKeys :execrows
delete from idempotency_keys where (user_id, key) in (
  select k.user_id, k.key from idempotency_keys k where k.created_at < sqlc.arg(now)::pg_catalog.timestamptz - interval '24 hours' limit 1000);

-- name: DeleteNotifications :execrows
delete from notifications where id in (
  select n.id from notifications n
  where n.read_at < sqlc.arg(now)::pg_catalog.timestamptz - interval '90 days' or n.read_at is null and n.created_at < sqlc.arg(now)::timestamptz - interval '1 year' limit 1000);

-- name: DeleteDeliveries :execrows
delete from webhook_deliveries where id in (
  select d.id from webhook_deliveries d where d.created_at < sqlc.arg(now)::pg_catalog.timestamptz - interval '30 days' limit 1000);

-- The lock is for one that is attached to a task at this moment.
-- name: MarkLooseUploads :execrows
update files set deleted_at = now() where id in (
  select f.id from files f where f.task_id is null and f.deleted_at is null and f.created_at < sqlc.arg(now)::pg_catalog.timestamptz - interval '24 hours'
  limit 1000 for update skip locked);

-- The locks leave out what is being restored at this moment. A living workspace is not locked, because its changes take
-- their locks in another order.
-- name: ProjectsToPurge :many
with old as (
  select w.id from workspaces w where w.deleted_at < sqlc.arg(now)::pg_catalog.timestamptz - interval '30 days' for share skip locked
)
select p.id from projects p
where p.deleted_at < sqlc.arg(now)::pg_catalog.timestamptz - interval '30 days' or p.workspace_id in (select old.id from old)
for share of p skip locked;

-- Subtasks come before their parents, which would otherwise be missing to them.
-- name: TasksToPurge :many
select t.id, t.workspace_id, t.project_id, (p.key || '-' || t.number)::text as key,
       coalesce(w.deleted_at < sqlc.arg(now)::pg_catalog.timestamptz - interval '30 days', false)::boolean as with_workspace
from tasks t join projects p on p.id = t.project_id join workspaces w on w.id = t.workspace_id
where (t.deleted_at < sqlc.arg(now)::pg_catalog.timestamptz - interval '30 days' or t.project_id = any(@projects::uuid[]))
  and not exists (select 1 from tasks c where c.project_id = t.project_id and c.parent_id = t.id)
limit 1000 for update of t skip locked;

-- name: DetachFiles :exec
update files set project_id = null, task_id = null, comment_id = null, deleted_at = now() where task_id = any(@tasks::uuid[]);

-- name: DeleteHistoryOfTasks :exec
delete from events where task_id = any(@tasks::uuid[]) and not is_audit;

-- name: DeleteTasks :exec
delete from tasks where id = any(@tasks::uuid[]);

-- name: DeleteHistoryOfProjects :execrows
delete from events where (workspace_id, seq) in (
  select e.workspace_id, e.seq from events e where e.project_id = any(@projects::uuid[]) and not e.is_audit limit 1000);

-- name: DeleteProjects :execrows
delete from projects p where id = any(@projects::uuid[]) and not exists (select 1 from tasks t where t.project_id = p.id);

-- A workspace waits until its projects are gone and its files have left the disk.
-- name: WorkspacesToPurge :many
select w.id from workspaces w where w.deleted_at < sqlc.arg(now)::pg_catalog.timestamptz - interval '30 days'
  and not exists (select 1 from projects p where p.workspace_id = w.id)
  and not exists (select 1 from files f where f.workspace_id = w.id)
  and not exists (select 1 from exports e where e.workspace_id = w.id and e.storage_key is not null)
for update skip locked;

-- name: DeleteHistoryOfWorkspaces :execrows
delete from events where (workspace_id, seq) in (
  select e.workspace_id, e.seq from events e where e.workspace_id = any(@workspaces::uuid[]) and not e.is_audit limit 1000);

-- name: DeleteNotificationsOfWorkspaces :execrows
delete from notifications where id in (select n.id from notifications n where n.workspace_id = any(@workspaces::uuid[]) limit 1000);

-- name: DeleteDeliveriesOfWorkspaces :execrows
delete from webhook_deliveries where id in (select d.id from webhook_deliveries d where d.workspace_id = any(@workspaces::uuid[]) limit 1000);

-- name: DeleteImportItemsOfWorkspaces :execrows
delete from import_items where (import_id, kind, source_id) in (
  select i.import_id, i.kind, i.source_id from import_items i where i.workspace_id = any(@workspaces::uuid[]) limit 1000);

-- The tables named here refer to members, and PostgreSQL could refuse to delete those first. The rest goes with the
-- workspace, also the audit entries, which this role cannot delete itself.
-- name: DeleteWorkspaces :execrows
with settings as (delete from notification_settings where workspace_id = any(@workspaces::uuid[])),
  saved as (delete from views where workspace_id = any(@workspaces::uuid[])),
  hooks as (delete from webhooks where workspace_id = any(@workspaces::uuid[])),
  sources as (delete from imports where workspace_id = any(@workspaces::uuid[])),
  people as (delete from workspace_members where workspace_id = any(@workspaces::uuid[]))
delete from workspaces w where w.id = any(@workspaces::uuid[]);

-- The delay keeps running backups complete. The lock keeps two servers from deleting the same content.
-- name: FilesToForget :many
select id, storage_key from files where deleted_at < sqlc.arg(now)::pg_catalog.timestamptz - interval '7 days' limit 100 for update skip locked;

-- name: ForgetFiles :exec
delete from files where id = any(@ids::uuid[]);

-- Notes the contents that nobody has, and gives back those that nobody has had for 7 days. Their notes are gone then: if
-- deleting a content fails, it is noted anew.
-- name: ForgetLost :many
with noted as (
  insert into auth.lost_contents (storage_key, since) select unnest(@keys::text[]), sqlc.arg(now)::pg_catalog.timestamptz on conflict do nothing
)
delete from auth.lost_contents where storage_key = any(@keys::text[]) and since < sqlc.arg(now)::pg_catalog.timestamptz - interval '7 days'
returning storage_key;

-- name: KeysInUse :many
select storage_key from files where storage_key = any(@keys::text[])
union all select avatar_key::text from auth.users where avatar_key = any(@keys::text[])
union all select content_key::text from imports where content_key = any(@keys::text[])
union all select storage_key::text from exports where storage_key = any(@keys::text[]);
