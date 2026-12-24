-- name: SchemaVersion :one
select coalesce(max(version_id), 0)::bigint from goose_db_version where is_applied;

-- name: AboutInstallation :one
select name, password_sign_in from auth.instance_settings;
