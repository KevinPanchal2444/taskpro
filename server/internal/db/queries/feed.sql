-- name: NewestNumbers :many
select workspace_id, last_seq from workspace_counters where workspace_id = any(@workspaces::uuid[]);

-- name: FeedEpoch :one
select feed_epoch from auth.instance_settings;
