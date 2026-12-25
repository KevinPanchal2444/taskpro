-- name: InvitationsAfter :many
select id, email, role, project_id, project_role, invited_by, last_sent_at, expires_at from invitations
where workspace_id = app.workspace_id() and accepted_at is null and cancelled_at is null and id > @after order by id limit @most;

-- An invitation that is too old but still open would block a new one.
-- name: CancelOldInvitations :many
update invitations set cancelled_at = now()
where workspace_id = app.workspace_id() and email = any(@emails::text[]) and accepted_at is null and cancelled_at is null and expires_at <= now()
returning id;

-- name: TakenAddresses :many
select coalesce(email, '')::text as email, 'member'::text as why from people where email = any(@emails::text[]) and removed_at is null
union all
select email, 'invited' from invitations
where workspace_id = app.workspace_id() and email = any(@emails) and accepted_at is null and cancelled_at is null;

-- name: AddInvitation :one
insert into invitations (workspace_id, email, role, project_id, project_role, invited_by, last_sent_at, expires_at)
values (app.workspace_id(), @email, @role, sqlc.narg(project), sqlc.narg(project_role), app.user_id(), case when @mailed::bool then now() end, now() + interval '7 days')
returning id, expires_at;

-- name: ProlongInvitation :one
update invitations set last_sent_at = case when @mailed::bool then now() else last_sent_at end, expires_at = now() + interval '7 days'
where workspace_id = app.workspace_id() and id = @id and accepted_at is null and cancelled_at is null
returning expires_at;

-- name: CancelInvitation :execrows
update invitations set cancelled_at = now()
where workspace_id = app.workspace_id() and id = @id and accepted_at is null and cancelled_at is null;

-- LockWorkspace for somebody who is not a member yet: for them app.workspace_id() is null, which locks nothing.
-- name: LockWorkspaceToJoin :exec
select pg_advisory_xact_lock(hashtextextended((@workspace_id::uuid)::text, 0));

-- The state says why the invitation cannot be accepted any more; empty if it can.
-- name: InvitationOf :one
select i.id, i.workspace_id, i.email, i.role, i.invited_by, i.project_id, i.project_role, coalesce(p.name, '')::text as project, w.name as workspace, w.slug, u.name as person,
  (u.deactivated_at is null and exists (select 1 from workspace_members m
    where m.workspace_id = i.workspace_id and m.user_id = i.invited_by and m.removed_at is null))::bool as person_there,
  exists (select 1 from auth.users a where a.email = i.email) as has_account,
  (case when w.deleted_at is not null then 'workspace_deleted'
        when i.accepted_at is not null then 'used'
        when i.cancelled_at is not null or u.deactivated_at is not null or u.deleted_at is not null then 'cancelled'
        when i.expires_at <= @now then 'too_old'
        else '' end)::text as state
from invitations i join workspaces w on w.id = i.workspace_id join auth.users u on u.id = i.invited_by left join projects p on p.id = i.project_id
where i.id = @id;

-- name: UseInvitation :execrows
update invitations set accepted_at = @now, accepted_by = @user_id::uuid
where id = @id and accepted_at is null and cancelled_at is null;

-- name: JoinInvitedProject :exec
insert into project_members (workspace_id, project_id, user_id, role) values (@workspace_id, @project, @person, @role);

-- Whoever has left has a row already. Nothing happens to somebody who is a member now.
-- name: Join :execrows
insert into workspace_members as m (workspace_id, user_id, role) values (@workspace_id, @user_id, @role)
on conflict (workspace_id, user_id) do update set role = excluded.role, role_id = null, joined_at = excluded.joined_at, removed_at = null
where m.removed_at is not null;
