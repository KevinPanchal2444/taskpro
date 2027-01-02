-- For the command admin rotate-key, which works as the owner of the tables. A test compares this list with the columns whose
-- names end with _sealed.

-- name: SealedProviders :many
select id, issuer, client_secret_sealed from auth.identity_providers;

-- name: SealProviders :exec
update auth.identity_providers p set client_secret_sealed = n.sealed
from (select unnest(@ids::uuid[]) as id, unnest(@sealed::bytea[]) as sealed) n where p.id = n.id;

-- name: SealedSecondSteps :many
select user_id, secret_sealed from auth.totp;

-- name: SealSecondSteps :exec
update auth.totp t set secret_sealed = n.sealed
from (select unnest(@ids::uuid[]) as id, unnest(@sealed::bytea[]) as sealed) n where t.user_id = n.id;

-- name: SealedWebhooks :many
select id, secret_sealed, old_secret_sealed from webhooks;

-- name: SealWebhooks :exec
update webhooks w set secret_sealed = n.sealed
from (select unnest(@ids::uuid[]) as id, unnest(@sealed::bytea[]) as sealed) n where w.id = n.id;

-- name: SealOldOfWebhooks :exec
update webhooks w set old_secret_sealed = n.sealed
from (select unnest(@ids::uuid[]) as id, unnest(@sealed::bytea[]) as sealed) n where w.id = n.id;

-- name: SealedImports :many
select id, coalesce(options->>'address', '')::text as address, credentials_sealed from imports where credentials_sealed is not null;

-- name: SealImports :exec
update imports i set credentials_sealed = n.sealed
from (select unnest(@ids::uuid[]) as id, unnest(@sealed::bytea[]) as sealed) n where i.id = n.id;

-- name: NoteKeyChange :exec
insert into auth.security_events (kind, user_agent) values ('secret_key_changed', 'command line');

-- name: RetireKey :exec
insert into auth.retired_keys (fingerprint) values (@fingerprint);

-- name: KeyChangedAfter :one
select exists (select from auth.retired_keys where retired_at > @moment);

-- name: KeyRetiredAt :one
select retired_at from auth.retired_keys where fingerprint = @fingerprint;
