-- For the commands backup and restore, which work as the owner of the tables.

-- name: NoteBackup :exec
update auth.instance_settings set last_backup_at = @made_at::pg_catalog.timestamptz, last_backup_bytes = @bytes::bigint;

-- name: LastTrial :one
select last_trial_at from auth.instance_settings;

-- name: NoteTrial :exec
update auth.instance_settings set last_trial_at = @tried_at::pg_catalog.timestamptz;

-- name: StoredFiles :many
select storage_key, sha256, (deleted_at is not null)::bool as deleted from files order by storage_key;

-- What follows runs after a restore, before anybody can use the database. Somebody may have ended a session after the
-- backup, and all that was waiting has long been sent.

-- name: RenewEpoch :exec
update auth.instance_settings set feed_epoch = uuidv7(), updated_at = now();

-- name: EndAllSessions :exec
update auth.sessions set ended_at = now() where ended_at is null;

-- name: DropWaitingJobs :exec
delete from river.river_job where finalized_at is null;

-- name: DropWaitingDeliveries :exec
delete from webhook_deliveries where state = 'waiting';

-- The jobs that mail and push look for these again by themselves.
-- name: SilenceNotifications :exec
update notifications set emailed_at = coalesce(emailed_at, now()), pushed_at = coalesce(pushed_at, now()) where emailed_at is null or pushed_at is null;

-- name: NoteRestore :exec
insert into auth.security_events (kind, user_agent, data) values ('restored', 'command line', jsonb_build_object('backup', @backup::text));

-- name: WorkingTokens :many
select u.email, w.slug as workspace, t.name, t.created_at from auth.api_tokens t
join auth.users u on u.id = t.user_id join workspaces w on w.id = t.workspace_id
where t.revoked_at is null and t.expires_at > now() order by u.email, w.slug, t.name, t.id;
