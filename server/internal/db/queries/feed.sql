-- name: NewestNumbers :many
select workspace_id, last_seq from workspace_counters where workspace_id = any(@workspaces::uuid[]);

-- Who of these people still belongs to which of these workspaces.
-- name: StillThere :many
select m.workspace_id, m.user_id from workspace_members m join workspaces w on w.id = m.workspace_id
where m.workspace_id = any(@workspaces::uuid[]) and m.user_id = any(@people::uuid[]) and m.removed_at is null and w.deleted_at is null;

-- name: FeedEpoch :one
select feed_epoch from auth.instance_settings;
