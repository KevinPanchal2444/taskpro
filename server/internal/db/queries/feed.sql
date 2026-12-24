-- name: NewestNumbers :many
select workspace_id, last_seq from workspace_counters where workspace_id = any(@workspaces::uuid[]);
