-- For the commands backup and restore, which work as the owner of the tables.

-- name: NoteBackup :exec
update auth.instance_settings set last_backup_at = @made_at::pg_catalog.timestamptz, last_backup_bytes = @bytes::bigint;

-- The column is new in 0008, and a backup is also made before an older database is changed.
-- name: NoteMissing :exec
update auth.instance_settings set last_backup_missing = @missing;

-- name: LastTrial :one
select last_trial_at from auth.instance_settings;

-- name: NoteTrial :exec
update auth.instance_settings set last_trial_at = @tried_at::pg_catalog.timestamptz;

-- A backup also reads databases from before 0008, in which avatar_sha256 is missing and nobody has a picture.
-- name: StoredFiles :many
select storage_key::text as storage_key, sha256::bytea as sha256, deleted::bool as deleted from (
  select f.storage_key, f.sha256, f.deleted_at is not null as deleted from files f
  union all select u.avatar_key, decode(substr(to_jsonb(u) ->> 'avatar_sha256', 3), 'hex'), false from auth.users u where u.avatar_key is not null
) contents order by storage_key;

-- What follows runs after a restore, before anybody can use the database. Somebody may have ended a session after the
-- backup, and all that was waiting has long been sent.

-- name: RenewEpoch :exec
update auth.instance_settings set feed_epoch = uuidv7(), updated_at = now();

-- name: EndAllSessions :exec
update auth.sessions set ended_at = now() where ended_at is null;

-- name: DropWaitingJobs :exec
delete from river.river_job where finalized_at is null;

-- A backup is without the previews, because the server can make them again. New pictures go first.
-- name: RemakeThumbnails :exec
with pictures as (update files set has_thumbnail = false where width is not null and deleted_at is null returning id)
insert into river.river_job (kind, queue, priority, args) select 'make_thumbnail', 'pictures', 4, jsonb_build_object('file', id) from pictures;

-- The seven days until a content without an owner is deleted begin anew, so that one can still go back.
-- name: ForgetNotesOfLost :exec
delete from auth.lost_contents;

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
