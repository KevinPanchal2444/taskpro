-- Deleting an account, with the rights of taskpro_auth.

-- Where the person is a member, also in deleted workspaces, where somebody has invited their address, and where a token of
-- theirs has not ended. In the order in which the locks are taken.
-- name: PlacesOf :many
select w.id, (w.deleted_at is not null)::bool as is_deleted, (m.user_id is not null)::bool as is_member,
  array(select i.id from invitations i where i.workspace_id = w.id and i.accepted_at is null and i.cancelled_at is null
    and (i.email = (select u.email from auth.users u where u.id = @person) or i.invited_by = @person and m.user_id is not null) order by i.id)::uuid[] as invitations
from workspaces w left join workspace_members m on m.workspace_id = w.id and m.user_id = @person and m.removed_at is null
where m.user_id is not null or w.id in (
  select i.workspace_id from invitations i where i.email = (select u.email from auth.users u where u.id = @person) and i.accepted_at is null and i.cancelled_at is null)
  or w.id in (select t.workspace_id from auth.api_tokens t where t.user_id = @person and t.revoked_at is null)
order by w.id;

-- name: DeleteWorkspacesOf :exec
update workspaces set deleted_at = now() where id = any(@ids::uuid[]) and deleted_at is null;

-- name: LeaveEverywhere :exec
update workspace_members set removed_at = now() where user_id = @person and removed_at is null;

-- name: ForgetPerson :exec
select app.forget_person(@person::uuid, sqlc.arg(at)::pg_catalog.timestamptz);
