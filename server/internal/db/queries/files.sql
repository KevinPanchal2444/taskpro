-- The key of a content is the id of its file.
-- name: AddFile :exec
insert into files (id, workspace_id, uploaded_by, name, content_type, size_bytes, sha256, storage_key, width, height, turning)
values (@id, app.workspace_id(), app.user_id(), @name, @content_type, @size_bytes, @sha256, (@id::uuid)::text, @width, @height, @turning);

-- name: ShowFile :one
select id, name, content_type, size_bytes, width, height, turning, has_thumbnail, uploaded_by, comment_id, created_at, storage_key, sha256
from files where id = @id and deleted_at is null;

-- No row before it is attached: until then nobody else knows of it.
-- name: ProjectOfFile :one
select t.project_id from files f join tasks t on t.id = f.task_id where f.id = @id and f.deleted_at is null;

-- The ids grow with time, so this is also the order of uploading.
-- name: FilesOfTask :many
select id, name, content_type, size_bytes, width, height, turning, has_thumbnail, uploaded_by, comment_id, created_at, storage_key, sha256
from files where task_id = @task and deleted_at is null order by id limit 500;

-- No row for a file that is attached already, that somebody else has uploaded, or if the task is in the bin.
-- name: AttachFiles :many
update files f set project_id = t.project_id, task_id = t.id, comment_id = @comment
from tasks t where t.id = @task and t.deleted_at is null and f.id = any(@ids::uuid[])
  and f.task_id is null and f.deleted_at is null and f.uploaded_by = app.user_id()
returning f.id;

-- name: FileToRemove :one
select f.project_id, f.task_id, f.uploaded_by from files f join tasks t on t.id = f.task_id where f.id = @id and f.deleted_at is null and t.deleted_at is null;

-- name: RemoveFile :execrows
update files set deleted_at = now() where id = @id and deleted_at is null;

-- name: RemoveFilesOfComment :many
update files set deleted_at = now() where comment_id = @comment and deleted_at is null returning id;

-- For the job make_thumbnail.
-- name: PictureOf :one
select storage_key, turning from files where id = @id and deleted_at is null and not has_thumbnail;

-- name: NoteThumbnail :exec
update files set has_thumbnail = true where id = @id;
