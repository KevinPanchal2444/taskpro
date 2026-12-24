-- name: SchemaVersion :one
select coalesce(max(version_id), 0)::bigint from goose_db_version where is_applied;
