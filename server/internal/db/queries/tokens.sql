-- API tokens: what a script sends instead of a cookie. The moment always comes from the server as @now.

-- Who a token stands for, and in which workspace. Whoever was away and has come back since does not get their old tokens back.
-- name: TokenInUse :one
select t.id, t.user_id, t.workspace_id, t.scopes[1]::text as scope, u.email, u.timezone,
  (t.last_used_at is null or t.last_used_at < sqlc.arg(today)::pg_catalog.timestamptz)::bool as new_day
from auth.api_tokens t join auth.users u on u.id = t.user_id
join workspaces w on w.id = t.workspace_id
join workspace_members m on m.workspace_id = t.workspace_id and m.user_id = t.user_id
where t.token_hash = @token_hash and t.revoked_at is null and t.expires_at > @now
  and u.deactivated_at is null and u.deleted_at is null and w.deleted_at is null
  and m.removed_at is null and m.joined_at <= t.created_at and (m.role in ('owner', 'admin') or w.members_create_tokens);

-- name: TouchToken :exec
update auth.api_tokens set last_used_at = @now where id = @id;

-- No row if the person is not in the workspace.
-- name: MayHaveToken :one
select (m.role in ('owner', 'admin') or w.members_create_tokens)::bool as allowed,
  (select count(*) from auth.api_tokens t where t.user_id = m.user_id and t.revoked_at is null and t.expires_at > @now) as present
from workspace_members m join workspaces w on w.id = m.workspace_id
where m.workspace_id = @workspace_id and m.user_id = @user_id and m.removed_at is null and w.deleted_at is null;

-- name: AddToken :one
insert into auth.api_tokens (user_id, workspace_id, name, token_hash, scopes, created_at, expires_at)
values (@user_id, @workspace_id, @name, @token_hash, array[sqlc.arg(scope)::text], @now, @expires_at) returning id;

-- Those that have ended stay in the list, so that somebody whose script no longer works sees why.
-- name: TokensOf :many
select t.id, t.name, t.scopes[1]::text as scope, w.name as workspace, t.created_at, t.expires_at, t.last_used_at,
  (t.expires_at > @now and w.deleted_at is null and coalesce(m.removed_at is null and m.joined_at <= t.created_at
    and (m.role in ('owner', 'admin') or w.members_create_tokens), false))::bool as works
from auth.api_tokens t join workspaces w on w.id = t.workspace_id
left join workspace_members m on m.workspace_id = t.workspace_id and m.user_id = t.user_id
where t.user_id = @user_id and t.revoked_at is null order by t.created_at desc, t.id;

-- name: RevokeToken :one
update auth.api_tokens set revoked_at = @now where id = @id and user_id = @user_id and revoked_at is null returning workspace_id;

-- name: RevokeTokensOf :many
update auth.api_tokens set revoked_at = @now where user_id = @user_id and revoked_at is null returning id, workspace_id;
