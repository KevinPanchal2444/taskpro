-- name: SchemaVersion :one
select coalesce(max(version_id), 0)::bigint from goose_db_version where is_applied;

-- name: AboutInstallation :one
select name, password_sign_in from auth.instance_settings;

-- name: AddInstallation :exec
insert into auth.instance_settings default values on conflict do nothing;

-- name: SetupState :one
select feed_epoch, (setup_completed_at is null)::bool as open from auth.instance_settings;

-- Of two at the same moment, the second waits for the first and then changes nothing.
-- name: CompleteSetup :execrows
update auth.instance_settings set setup_completed_at = @now::timestamptz, updated_at = @now where setup_completed_at is null;

-- name: AddFirstUser :one
insert into auth.users (email, name, password_hash, is_instance_admin, created_at, updated_at)
values (@email, @name, @password_hash::text, true, @now, @now) returning id;
