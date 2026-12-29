-- name: ProjectOfComment :one
select project_id from comments where id = @id;

-- The ids grow with time, so this is also the order of writing.
-- The page ends early behind the comment with which it has this many bytes.
-- name: CommentsOfTask :many
select id, task_id, author_id, external_author, body, created_at, edited_at from (
  select c.*, sum(octet_length(c.body)) over (order by c.id) - octet_length(c.body) as bytes_before
  from (select * from comments where task_id = @task and id > @after order by id limit @most) c
) page where bytes_before < @most_bytes::bigint order by id;

-- No row if the task is in the bin, where nothing can be edited.
-- name: CommentToChange :one
select c.project_id, c.task_id, c.author_id, c.body from comments c join tasks t on t.id = c.task_id where c.id = @id and t.deleted_at is null;

-- name: AddComment :one
insert into comments (workspace_id, project_id, task_id, author_id, body)
select app.workspace_id(), t.project_id, t.id, app.user_id(), @body from tasks t where t.id = @task and t.deleted_at is null
returning id, task_id, author_id, external_author, body, created_at, edited_at;

-- name: ChangeComment :one
update comments set body = @body where id = @id returning id, task_id, author_id, external_author, body, created_at, edited_at;

-- name: ShowComment :one
select id, task_id, author_id, external_author, body, created_at, edited_at from comments where id = @id;

-- name: DeleteComment :execrows
delete from comments where id = @id;

-- What has happened to a task. After it has moved, its past in a project that the person cannot see stays hidden, also from
-- those who may read the audit log.
-- name: HistoryOfTask :many
select seq, kind, created_at, actor_id, via, project_id, task_id, person_id, subject_id, subject_version, data from events
where task_id = @task::uuid and seq > @after and project_id = any ((select app.projects_with('project.read', true))::uuid[]) order by seq limit @most;
