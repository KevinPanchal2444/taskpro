-- Single sign-on. The moment always comes from the server as @now, so that tests can set it.

-- name: SignInProviders :many
select id, name from auth.identity_providers where enabled order by lower(name), id;

-- name: Providers :many
select sqlc.embed(p), (select count(*) from auth.user_identities i where i.provider_id = p.id) as people
from auth.identity_providers p order by lower(p.name), p.id;

-- name: Provider :one
select * from auth.identity_providers where id = @id;

-- name: ProviderToChange :one
select * from auth.identity_providers where id = @id for update;

-- A change of the provider waits until the sign-in that uses it has ended, and the other way round.
-- name: LockProvider :one
select * from auth.identity_providers where id = @id and enabled for share;

-- name: AddProvider :exec
insert into auth.identity_providers (id, name, issuer, client_id, client_secret_sealed, email_domains, vouches_for_addresses, creates_accounts, default_workspace_id, enabled, created_at, updated_at)
values (@id, @name, @issuer, @client_id, @client_secret_sealed, @email_domains, @vouches_for_addresses, @creates_accounts, sqlc.narg(default_workspace_id), @enabled, @now, @now);

-- name: ChangeProvider :execrows
update auth.identity_providers set name = @name, client_secret_sealed = @client_secret_sealed, email_domains = @email_domains, vouches_for_addresses = @vouches_for_addresses,
  creates_accounts = @creates_accounts, default_workspace_id = sqlc.narg(default_workspace_id), enabled = @enabled, updated_at = @now
where id = @id;

-- name: RemoveProvider :execrows
delete from auth.identity_providers where id = @id;

-- name: PersonOfIdentity :one
select u.id, (u.deactivated_at is not null or u.deleted_at is not null)::bool as off
from auth.user_identities i join auth.users u on u.id = i.user_id where i.provider_id = @provider_id and i.subject = @subject;

-- The lock makes another sign-in with the same address wait, so that only one account of a provider is connected.
-- name: PersonToConnect :one
select id, is_instance_admin, (password_hash is not null)::bool as has_password, (deactivated_at is not null or deleted_at is not null)::bool as off
from auth.users where email = @email for no key update;

-- Not in PersonToConnect, which would still answer with what was true before it waited.
-- name: IsConnected :one
select exists (select 1 from auth.user_identities where provider_id = @provider_id and user_id = @user_id);

-- Whoever wants into an account could guess wrongly until its password stops. Then it looks like one that never had any.
-- name: WasPasswordStopped :one
select exists (select 1 from auth.security_events e where e.user_id = sqlc.arg(user_id)::uuid and e.kind = 'password_stopped'
  and not exists (select 1 from auth.security_events later where later.user_id = e.user_id and later.kind = 'password_reset' and later.created_at > e.created_at));

-- name: AddIdentity :execrows
insert into auth.user_identities (provider_id, subject, user_id, created_at, last_used_at) values (@provider_id, @subject, @user_id, @now::timestamptz, @now)
on conflict (provider_id, subject) do nothing;

-- name: UseIdentity :execrows
update auth.user_identities set last_used_at = @now where provider_id = @provider_id and subject = @subject;

-- name: RemoveIdentity :execrows
delete from auth.user_identities where provider_id = @provider_id and user_id = @user_id;

-- name: RemoveIdentities :exec
delete from auth.user_identities where user_id = @user_id;

-- name: IdentitiesOf :many
select p.id, p.name, p.enabled, i.created_at as connected_at, i.last_used_at
from auth.identity_providers p left join auth.user_identities i on i.provider_id = p.id and i.user_id = @user_id
where p.enabled or i.user_id is not null order by lower(p.name), p.id;

-- Whether somebody can still sign in without this provider.
-- name: HasOtherWay :one
select (u.password_hash is not null and (u.is_instance_admin or coalesce((select password_sign_in from auth.instance_settings), true))
  or exists (select 1 from auth.user_identities i join auth.identity_providers p on p.id = i.provider_id where i.user_id = u.id and p.enabled and p.id <> @provider_id))::bool
from auth.users u where u.id = @user_id;

-- Nothing if the address has an account already, also one that somebody made at this moment.
-- name: AddUserOfProvider :one
insert into auth.users (email, name, created_at, updated_at) values (@email, @name, @now, @now) on conflict (email) do nothing returning id;

-- name: StartProviderSession :one
insert into auth.sessions (user_id, kind, token_hash, token_expires_at, expires_at, through_sso, confirmed_at, created_at, last_seen_at, ip, user_agent, device_name)
select u.id, 'web', @token_hash, @expires_at, @expires_at, true, @now::timestamptz, @now, @now, sqlc.narg(ip)::inet, @user_agent::text, @device_name::text
from auth.users u where u.id = @user_id and u.deactivated_at is null and u.deleted_at is null
for share of u
returning id;

-- name: EndProviderSessions :exec
update auth.sessions set ended_at = @now where user_id = @user_id and id <> @keep and through_sso and ended_at is null;

-- name: WorkspaceExists :one
select exists (select 1 from workspaces where id = @id and deleted_at is null);
