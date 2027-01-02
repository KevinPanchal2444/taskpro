-- What an instance administrator looks after. The moment always comes from the server as @now.

-- name: InstanceSettings :one
select name, who_creates_workspaces, security_log_days, min_password_length, password_sign_in, totp_required from auth.instance_settings;

-- Every change by an instance administrator begins with it, so they wait for each other. Otherwise two could take the
-- right from each other at once, and nobody would have it.
-- name: LockInstance :one
select name, who_creates_workspaces, security_log_days, min_password_length, password_sign_in, totp_required from auth.instance_settings for update;

-- name: ChangeInstance :exec
update auth.instance_settings set name = @name, who_creates_workspaces = @who_creates_workspaces, security_log_days = @security_log_days,
  min_password_length = @min_password_length, password_sign_in = @password_sign_in, totp_required = @totp_required, updated_at = @now;

-- name: StillAdmin :one
select exists (select 1 from auth.sessions s join auth.users u on u.id = s.user_id
  where s.id = @session and s.ended_at is null and u.is_instance_admin and u.deactivated_at is null and u.deleted_at is null);

-- How many people the two switches about the sign-in concern.
-- name: PeopleWithout :one
select count(*) filter (where not u.is_instance_admin and not exists (
    select 1 from auth.user_identities i join auth.identity_providers p on p.id = i.provider_id where i.user_id = u.id and p.enabled)) as provider,
  count(*) filter (where u.password_hash is not null and not exists (select 1 from auth.totp t where t.user_id = u.id and t.activated_at is not null)) as second_step
from auth.users u where u.deactivated_at is null and u.deleted_at is null;

-- name: AnyProvider :one
select exists (select 1 from auth.identity_providers where enabled);

-- The page begins after a name and an id, as they were on the page before. The row itself may have another name by now. The index on sessions holds only those that have not ended, so all are
-- read once for the page and not once for each person.
-- name: PeopleOfInstance :many
with page as (
  select u.id, u.name, u.email, u.is_instance_admin, u.created_at, u.deactivated_at, (u.password_hash is not null)::bool as has_password from auth.users u
  where u.deleted_at is null and (strpos(lower(u.name), lower(@words::text)) > 0 or strpos(u.email, lower(@words)) > 0)
    and (sqlc.narg(after)::uuid is null or (lower(u.name), u.id) > (lower(@after_name::text), sqlc.narg(after)))
  order by lower(u.name), u.id limit @most
), seen as (
  select s.user_id, max(s.last_seen_at) as at from auth.sessions s where s.user_id in (select id from page) group by s.user_id
)
select page.*, exists (select 1 from auth.totp t where t.user_id = page.id and t.activated_at is not null) as has_second_step,
  greatest(seen.at, (select max(t.last_used_at) from auth.api_tokens t where t.user_id = page.id))::timestamptz as last_used_at,
  (select coalesce(jsonb_agg(jsonb_build_object('id', w.id, 'name', w.name, 'alone', not exists (
      select 1 from workspace_members o join auth.users x on x.id = o.user_id
      where o.workspace_id = m.workspace_id and o.user_id <> page.id and o.removed_at is null and x.deleted_at is null)) order by lower(w.name), w.id), '[]')
    from workspace_members m join workspaces w on w.id = m.workspace_id and w.deleted_at is null
    where m.user_id = page.id and m.role = 'owner' and m.removed_at is null and not exists (
      select 1 from workspace_members o join auth.users x on x.id = o.user_id
      where o.workspace_id = m.workspace_id and o.user_id <> page.id and o.role = 'owner' and o.removed_at is null and x.deactivated_at is null and x.deleted_at is null))::jsonb as only_owner_of
from page left join seen on seen.user_id = page.id order by lower(page.name), page.id;

-- name: PersonToChange :one
select is_instance_admin, (deactivated_at is null)::bool as active from auth.users where id = @id and deleted_at is null for no key update;

-- name: OtherAdmin :one
select exists (select 1 from auth.users where id <> @id and is_instance_admin and deactivated_at is null and deleted_at is null);

-- name: SetInstanceAdmin :exec
update auth.users set is_instance_admin = @is_instance_admin, updated_at = @now where id = @id;

-- name: SetActive :exec
update auth.users set deactivated_at = case when @active::bool then null else sqlc.arg(now)::pg_catalog.timestamptz end, updated_at = @now where id = @id;

-- name: EndAppCodes :exec
delete from auth.auth_codes where user_id = @user_id;

-- In the order in which their locks are taken. alone means that nobody else is there, active or not.
-- name: OwnedWorkspaces :many
select m.workspace_id, w.name, not exists (
    select 1 from workspace_members o join auth.users x on x.id = o.user_id
    where o.workspace_id = m.workspace_id and o.user_id <> m.user_id and o.removed_at is null and x.deleted_at is null) as alone, exists (
    select 1 from workspace_members o join auth.users x on x.id = o.user_id
    where o.workspace_id = m.workspace_id and o.user_id <> m.user_id and o.role = 'owner' and o.removed_at is null and x.deactivated_at is null and x.deleted_at is null) as has_other
from workspace_members m join workspaces w on w.id = m.workspace_id and w.deleted_at is null
where m.user_id = @user_id and m.role = 'owner' and m.removed_at is null order by m.workspace_id;

-- name: SecurityLog :many
select e.id, e.created_at, e.kind, e.ip, e.user_agent, e.user_id, u.name as person, u.email, e.actor_id, a.name as actor, (e.data->'changes')::jsonb as changes
from auth.security_events e left join auth.users u on u.id = e.user_id left join auth.users a on a.id = e.actor_id
where e.id < @before and e.id >= @not_before and (sqlc.narg(person)::uuid is null or e.user_id = sqlc.narg(person))
  and (sqlc.narg(since)::timestamptz is null or e.created_at >= sqlc.narg(since)) and (sqlc.narg(until)::timestamptz is null or e.created_at < sqlc.narg(until))
order by e.id desc limit @most;

-- Names only. How large they are comes from app.workspace_sizes, which this tool cannot read.
-- name: WorkspacesOfInstance :many
with page as (
  select w.id, w.name, w.slug, w.created_at, w.deleted_at from workspaces w
  where strpos(lower(w.name), lower(@words::text)) > 0
    and (sqlc.narg(after)::uuid is null or (lower(w.name), w.id) > (lower(@after_name::text), sqlc.narg(after)))
  order by lower(w.name), w.id limit @most
), owners as (
  select m.workspace_id, count(*) filter (where u.deactivated_at is null and u.deleted_at is null) as active,
    jsonb_agg(jsonb_build_object('id', u.id, 'name', u.name, 'email', u.email, 'active', u.deactivated_at is null and u.deleted_at is null) order by lower(u.name), u.id) as people
  from workspace_members m join auth.users u on u.id = m.user_id
  where m.workspace_id in (select id from page) and m.role = 'owner' and m.removed_at is null group by m.workspace_id
)
select page.*, coalesce(owners.people, '[]')::jsonb as owners,
  -- Whom an administrator can name as owner, only where there is none any more.
  (select coalesce(jsonb_agg(jsonb_build_object('id', c.id, 'name', c.name, 'email', c.email, 'role', c.role)), '[]') from (
    select u.id, u.name, u.email, m.role from workspace_members m join auth.users u on u.id = m.user_id
    where coalesce(owners.active, 0) = 0 and page.deleted_at is null and m.workspace_id = page.id and m.removed_at is null and u.deactivated_at is null and u.deleted_at is null
    order by array_position(array['admin', 'member', 'guest'], m.role), lower(u.name), u.id limit 100) c)::jsonb as candidates
from page left join owners on owners.workspace_id = page.id
order by lower(page.name), page.id;

-- name: RestoreWorkspace :execrows
update workspaces set deleted_at = null where id = @id and deleted_at is not null;

-- name: HasMembers :one
select exists (select 1 from workspace_members where workspace_id = @id and removed_at is null);

-- name: WorkspaceOwned :one
select exists (select 1 from workspace_members m join auth.users u on u.id = m.user_id
  where m.workspace_id = w.id and m.role = 'owner' and m.removed_at is null and u.deactivated_at is null and u.deleted_at is null) as owned
from workspaces w where w.id = @id and w.deleted_at is null;

-- name: MemberToOwn :one
select m.role, m.role_id, r.name as role_name from workspace_members m join auth.users u on u.id = m.user_id
left join roles r on r.workspace_id = m.workspace_id and r.id = m.role_id
where m.workspace_id = @workspace_id and m.user_id = @user_id and m.removed_at is null and u.deactivated_at is null and u.deleted_at is null;

-- name: MakeOwner :exec
update workspace_members set role = 'owner', role_id = null where workspace_id = @workspace_id and user_id = @user_id and removed_at is null;

-- Also owners who are deactivated: they can come back, and nobody should have taken their place in silence.
-- name: WhoManages :many
select m.user_id from workspace_members m join auth.users u on u.id = m.user_id
where m.workspace_id = @workspace_id and m.removed_at is null and u.deleted_at is null and (m.role = 'owner' or m.role = 'admin' and u.deactivated_at is null) order by m.user_id;

-- name: MailForNewOwner :one
select u.email, u.locale, w.name as workspace, w.slug, o.name as person,
  (case when u.deleted_at is not null then 'person gone' when w.deleted_at is not null then 'workspace gone' else '' end)::text as not_needed
from auth.users u, workspaces w, auth.users o where u.id = @id and w.id = @workspace and o.id = @owner;

-- Without what a job is about, except which mail it is. The texts of the faults come from the package jobs and name nobody.
-- name: JobsOfInstance :many
select id, kind, coalesce(case when kind = 'send_mail' then args->>'mail' end, '')::text as mail, state::text as state, attempt::int as attempt, created_at, scheduled_at, finalized_at,
  coalesce(errors[cardinality(errors)]->>'error', '')::text as fault
from river.river_job
where id < @before and (sqlc.arg(kind)::text = '' or kind = sqlc.arg(kind))
  and case when @failed::bool then state in ('cancelled', 'discarded') else state in ('available', 'pending', 'retryable', 'running', 'scheduled') end
order by id desc limit @most;

-- Its outcome was about the try before.
-- name: JobToRetry :execrows
update river.river_job set metadata = metadata - 'outcome' where id = @id and state in ('cancelled', 'discarded', 'retryable', 'scheduled');

-- name: JobsFailed :one
select count(*) from river.river_job where state in ('cancelled', 'discarded');

-- name: AdminsToWarn :many
select u.id from auth.users u where u.is_instance_admin and u.deactivated_at is null and u.deleted_at is null
  and not exists (select 1 from river.river_job j where j.kind = 'send_mail' and j.args->>'mail' = sqlc.arg(mail)::text and j.args->>'id' = u.id::text
    and j.created_at > sqlc.arg(since)::pg_catalog.timestamptz);
