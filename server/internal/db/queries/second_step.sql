-- The second step: codes of an authenticator app, and recovery codes. The moment always comes from the server as @now.

-- What somebody may go on with who has entered only the password. secret_sealed is null before the set-up has begun.
-- name: PendingSession :one
select s.id, s.user_id, u.email, u.password_hash, t.secret_sealed, (t.activated_at is not null)::bool as active,
  coalesce((select totp_required from auth.instance_settings), false)::bool as required
from auth.sessions s join auth.users u on u.id = s.user_id left join auth.totp t on t.user_id = u.id
where s.token_hash = @token_hash and s.kind = 'web' and s.ended_at is null and s.needs_totp and s.token_expires_at > @now
  and u.deactivated_at is null and u.deleted_at is null
  and (u.is_instance_admin or coalesce((select password_sign_in from auth.instance_settings), true)); -- as PasswordOf

-- name: CompleteSession :execrows
update auth.sessions set token_hash = @token_hash, needs_totp = false, confirmed_at = @now::timestamptz, last_seen_at = @now, token_expires_at = @token_expires_at
where id = @id and token_hash = @old_token_hash and needs_totp and ended_at is null;

-- name: EndPendingSession :exec
update auth.sessions set ended_at = @now where token_hash = @token_hash and needs_totp and ended_at is null;

-- Nothing if the second step is on already: whoever wants another secret switches it off first.
-- name: OfferTotp :execrows
insert into auth.totp as t (user_id, secret_sealed) values (@user_id, @secret_sealed)
on conflict (user_id) do update set secret_sealed = excluded.secret_sealed, last_counter = 0 where t.activated_at is null;

-- name: OfferedTotp :one
select secret_sealed from auth.totp where user_id = @user_id and activated_at is null;

-- Only if it is still the secret for which the code was right.
-- name: ActivateTotp :execrows
update auth.totp set activated_at = sqlc.arg(now)::pg_catalog.timestamptz, last_counter = @counter
where user_id = @user_id and activated_at is null and secret_sealed = @secret_sealed;

-- Of two with the same code, the second waits for the first and then finds the code used.
-- name: UseTotp :execrows
update auth.totp set last_counter = @counter where user_id = @user_id and activated_at is not null and last_counter < @counter;

-- name: RemoveTotp :execrows
delete from auth.totp where user_id = @user_id and activated_at is not null;

-- name: TotpActive :one
select exists (select 1 from auth.totp where user_id = @user_id and activated_at is not null);

-- name: UseRecoveryCode :execrows
update auth.recovery_codes set used_at = sqlc.arg(now)::pg_catalog.timestamptz where user_id = @user_id and code_hash = @code_hash and used_at is null;

-- name: RemoveRecoveryCodes :exec
delete from auth.recovery_codes where user_id = @user_id;

-- name: AddRecoveryCodes :exec
insert into auth.recovery_codes (user_id, code_hash) select @user_id, unnest(@hashes::bytea[]);

-- name: SecondStepOf :one
select t.activated_at, (select count(*) from auth.recovery_codes r where r.user_id = u.id and r.used_at is null) as codes_left,
  coalesce((select totp_required from auth.instance_settings), false)::bool as required
from auth.users u left join auth.totp t on t.user_id = u.id and t.activated_at is not null where u.id = @id;

-- name: InstallationName :one
select coalesce((select name from auth.instance_settings), 'Taskpro')::text;

-- name: PersonOfAddress :one
select id from auth.users where email = @email and deleted_at is null;
