-- name: SchemaVersion :one
select coalesce(max(version_id), 0)::bigint from goose_db_version where is_applied;

-- name: AboutInstallation :one
select name, password_sign_in, min_password_length from auth.instance_settings;

-- name: PasswordsCount :one
select coalesce((select password_sign_in from auth.instance_settings), true)::bool;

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

-- name: AboutDatabase :one
select current_setting('server_version')::text as version, (select max(version_id) from goose_db_version where is_applied)::bigint as schema, (current_setting('fsync') = 'on' and current_setting('synchronous_commit') <> 'off')::bool as confirms;

-- name: ConfirmedWrite :exec
-- Goes to the disk like any change and changes nothing: nobody reads these messages.
select pg_logical_emit_message(true, 'taskpro', 'doctor');

-- name: LastBackup :one
select last_backup_at, last_trial_at, coalesce(last_backup_bytes, 0)::bigint as bytes, last_backup_missing, setup_completed_at from auth.instance_settings;
