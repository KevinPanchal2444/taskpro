-- The moment always comes from the server as @now, so that tests can set it.

-- name: LockThrottle :one
insert into auth.throttles as t (key, hits, window_start) values (@key, 0, @now)
on conflict (key) do update set hits = t.hits
returning hits, window_start, blocked_until;

-- name: SaveThrottle :exec
update auth.throttles set hits = @hits, window_start = @window_start, blocked_until = @blocked_until where key = @key;

-- name: ClearThrottle :exec
delete from auth.throttles where key = @key;

-- name: TakeBackThrottle :exec
update auth.throttles set hits = greatest(hits - 1, 0), blocked_until = null where key = @key;

-- Where signing in with a password is switched off, only instance administrators still have one: they must get in when the
-- provider is down. Everybody else gets the answer of a wrong password.
-- name: PasswordOf :one
select id, password_hash, exists (select 1 from auth.totp t where t.user_id = users.id and t.activated_at is not null) as has_code from auth.users
where email = @email and password_hash is not null and deactivated_at is null and deleted_at is null
  and (is_instance_admin or coalesce((select password_sign_in from auth.instance_settings), true));

-- The lock waits for a change of the password that is under way. The old one then starts no session any more.
-- Somebody with a second step, or who has to set one up, is not signed in by this yet.
-- name: StartSession :one
with step as (
  select exists (select 1 from auth.totp t where t.user_id = @user_id and t.activated_at is not null) as has_code,
         coalesce((select totp_required from auth.instance_settings), false)::bool as is_required
), started as (
  insert into auth.sessions (user_id, kind, token_hash, needs_totp, token_expires_at, expires_at, confirmed_at, created_at, last_seen_at, ip, user_agent, device_name)
  select u.id, 'web', @token_hash, step.has_code or step.is_required,
         case when step.has_code or step.is_required then sqlc.arg(step_expires_at)::pg_catalog.timestamptz else sqlc.arg(token_expires_at)::pg_catalog.timestamptz end,
         @expires_at, @now::timestamptz, @now, @now, sqlc.narg(ip)::inet, @user_agent::text, @device_name::text
  from auth.users u cross join step where u.id = @user_id and u.password_hash = @password_hash::text and u.deactivated_at is null and u.deleted_at is null
  for share of u
  returning id, needs_totp
)
select started.id, started.needs_totp, step.has_code from started cross join step;

-- name: SessionOfToken :one
select s.id, s.user_id, u.email, u.timezone, u.is_instance_admin, s.confirmed_at, s.last_seen_at
from auth.sessions s join auth.users u on u.id = s.user_id
where s.token_hash = @token_hash and s.kind = 'web' and s.ended_at is null and not s.needs_totp
  and s.token_expires_at > @now and s.expires_at > @now::timestamptz
  and u.deactivated_at is null and u.deleted_at is null;

-- name: TouchSession :exec
update auth.sessions set last_seen_at = @now, token_expires_at = @token_expires_at
where id = @id;

-- Of two confirmations at the same moment only the first finds the old token.
-- name: RenewSession :execrows
update auth.sessions set token_hash = @token_hash, confirmed_at = @now
where id = @id and token_hash = @old_token_hash and ended_at is null;

-- name: EndSessionOfToken :exec
update auth.sessions set ended_at = @now where token_hash = @token_hash and ended_at is null;

-- name: EndSession :execrows
update auth.sessions set ended_at = @now where id = @id and user_id = @user_id and ended_at is null;

-- name: EndOtherSessions :execrows
update auth.sessions set ended_at = @now where user_id = @user_id and id <> @keep and ended_at is null;

-- name: SessionAlive :one
select exists (select 1 from auth.sessions where id = @id and ended_at is null);

-- name: SessionsOf :many
select id, kind, device_name, ip, created_at, last_seen_at, (id = @current)::bool as current from auth.sessions
where user_id = @user_id and ended_at is null and not needs_totp and expires_at > @now and (kind = 'app' or token_expires_at > @now)
order by last_seen_at desc, id;

-- name: AddSecurityEvent :exec
insert into auth.security_events (created_at, kind, user_id, actor_id, ip, user_agent, data)
values (@now, @kind, sqlc.narg(user_id)::uuid, coalesce(sqlc.narg(actor_id)::uuid, sqlc.narg(user_id)::uuid), sqlc.narg(ip), sqlc.narg(user_agent),
        jsonb_strip_nulls(jsonb_build_object('session', sqlc.narg(session)::uuid, 'changes', sqlc.narg(changes)::jsonb)));

-- name: SecurityEventsOf :many
select id, created_at, kind, ip, user_agent, (actor_id is distinct from user_id)::bool as by_other from auth.security_events
where user_id = @user_id::uuid and id < @before order by id desc limit @most;

-- name: ProfileOf :one
select id, email, name, avatar_key, locale, timezone, is_instance_admin,
  (password_hash is not null and (is_instance_admin or coalesce((select password_sign_in from auth.instance_settings), true)))::bool as has_password
from auth.users where id = @id;

-- name: WorkspacesOf :many
select w.id, w.name, w.slug, m.role, m.role_id, r.name as role_name from workspace_members m join workspaces w on w.id = m.workspace_id
left join roles r on r.workspace_id = m.workspace_id and r.id = m.role_id
where m.user_id = @user_id and m.removed_at is null and w.deleted_at is null order by lower(w.name), w.id;

-- name: ChangeProfile :exec
update auth.users set name = coalesce(sqlc.narg(name), name), locale = coalesce(sqlc.narg(locale), locale),
  timezone = coalesce(sqlc.narg(timezone), timezone), updated_at = @now
where id = @id and deleted_at is null;

-- name: SetAvatar :exec
update auth.users set avatar_key = sqlc.narg(key), avatar_sha256 = sqlc.narg(sha256), updated_at = @now where id = @id and deleted_at is null;

-- name: ShortestPassword :one
select coalesce((select min_password_length from auth.instance_settings), 15)::int;

-- name: SetPassword :exec
update auth.users set password_hash = @password_hash::text, updated_at = @now where id = @id;

-- name: StopPassword :execrows
update auth.users set password_hash = null, updated_at = @now where id = @id and password_hash = @password_hash::text;

-- In one statement, so that an address without an account takes as many trips. The person is locked before the older
-- links, as PersonOfLink does it. Otherwise the two could wait for each other. Nobody gets one for a password that would
-- not let them in, see PasswordOf.
-- name: AddResetLink :one
with person as (
  select id from auth.users where email = @email and deactivated_at is null and deleted_at is null
    and (is_instance_admin or coalesce((select password_sign_in from auth.instance_settings), true)) for no key update
), older as (
  update auth.email_tokens t set used_at = @now from person
  where t.user_id = person.id and t.purpose = 'reset_password' and t.used_at is null
)
insert into auth.email_tokens (id, user_id, purpose, created_at, expires_at)
select @id, person.id, 'reset_password', @now, @expires_at from person
returning user_id;

-- name: AddAddressChange :exec
insert into auth.email_tokens (id, user_id, purpose, new_email, created_at, expires_at) values
  (@confirm_id, @user_id, 'change_email', @new_email::text, @now, @expires_at),
  (@stop_id, @user_id, 'stop_email_change', @new_email, @now, @expires_at);

-- The lock makes all other uses of this person's links wait. UseLink then sees whether one of them was first.
-- name: PersonOfLink :one
select u.id, u.email, u.name, t.new_email from auth.email_tokens t join auth.users u on u.id = t.user_id
where t.id = @id and t.purpose = @purpose and t.used_at is null and t.expires_at > @now
  and u.deactivated_at is null and u.deleted_at is null
  and (t.purpose <> 'reset_password' or u.is_instance_admin or coalesce((select password_sign_in from auth.instance_settings), true)) -- as PasswordOf
for no key update of u;

-- name: UseLink :execrows
update auth.email_tokens set used_at = @now where id = @id and used_at is null;

-- name: EndLinks :exec
update auth.email_tokens set used_at = @now where user_id = @user_id and used_at is null;

-- name: EndAddressChange :exec
update auth.email_tokens set used_at = @now
where user_id = @user_id and purpose in ('change_email', 'stop_email_change') and used_at is null;

-- Changes of one person wait for each other. Rows that only refer to the person do not wait, and hold nobody up: with "for
-- update" they would, and could have something that the other one needs next.
-- name: LockPerson :one
select email from auth.users where id = @id for no key update;

-- name: ChangeAddress :exec
update auth.users set email = @email, updated_at = @now where id = @id;

-- name: MakeAdmin :one
update auth.users set is_instance_admin = true, updated_at = @now
where email = @email and deactivated_at is null and deleted_at is null returning id;

-- Nothing if the address has an account already, also one that somebody made at this moment.
-- name: AddUser :one
insert into auth.users (email, name, password_hash, created_at, updated_at) values (@email, @name, @password_hash::text, @now, @now)
on conflict (email) do nothing returning id;
