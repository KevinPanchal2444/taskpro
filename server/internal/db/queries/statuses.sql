-- The project whose permissions decide about a status. No row if the person cannot see it.
-- name: ProjectOfStatus :one
select project_id from statuses where id = @id;

-- name: AddStatus :one
insert into statuses (workspace_id, project_id, name, category, color, position)
values (app.workspace_id(), @project, @name, @category, @color, @position) returning id;

-- name: ChangeStatus :execrows
update statuses set name = coalesce(sqlc.narg(name), name), category = coalesce(sqlc.narg(category), category), color = coalesce(sqlc.narg(color), color)
where id = @id;

-- name: PlaceStatus :execrows
update statuses set position = @position where id = @id;

-- Those in the bin count too, because they can come back.
-- name: TasksWithStatus :one
select count(*) from tasks where project_id = @project and status_id = @status;

-- Waits for tasks that are getting this status at this moment. Later ones find it gone.
-- name: LockStatus :exec
select id from statuses where id = @id for update;

-- name: ReplaceStatus :exec
update tasks set status_id = @replacement where project_id = @project and status_id = @status;

-- name: DeleteStatus :execrows
delete from statuses where id = @id;
