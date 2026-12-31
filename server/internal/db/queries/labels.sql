-- The rules show guests only the labels that are used in their projects.
-- name: Labels :many
select id, name, color from labels order by lower(name), id;

-- name: LabelToChange :one
select name, color from labels where id = @id;

-- name: AddLabel :one
insert into labels (workspace_id, name, color) values (app.workspace_id(), @name, @color) returning id;

-- name: ChangeLabel :execrows
update labels set name = coalesce(sqlc.narg(name), name), color = coalesce(sqlc.narg(color), color) where id = @id;

-- It disappears from all tasks, also from those that the person cannot see.
-- name: DeleteLabel :execrows
delete from labels where id = @id;

-- name: TaskTypes :many
select id, name, icon, color, position, is_default, archived_at from task_types order by position, id;

-- name: AddType :one
insert into task_types (workspace_id, name, icon, color, position) values (app.workspace_id(), @name, @icon, @color, @position) returning id;

-- name: ChangeType :execrows
update task_types set name = @name, icon = @icon, color = @color, archived_at = case when @archived::boolean then coalesce(archived_at, now()) end where id = @id;

-- The old one first, because there is never more than one.
-- name: ClearDefaultType :exec
update task_types set is_default = false where is_default;

-- name: SetDefaultType :exec
update task_types set is_default = true where id = @id;

-- name: PlaceTypes :exec
update task_types t set position = o.place from unnest(@ids::uuid[]) with ordinality as o (id, place) where o.id = t.id and t.position <> o.place;

-- name: LabelsOfTask :one
select array(select label_id from task_labels where task_id = @task order by label_id)::uuid[];

-- name: CountLabels :one
select count(*) from labels where id = any(@ids::uuid[]);

-- name: AddTaskLabels :exec
insert into task_labels (workspace_id, project_id, task_id, label_id) select app.workspace_id(), @project, @task, unnest(@ids::uuid[]) on conflict do nothing;

-- name: RemoveTaskLabels :exec
delete from task_labels where task_id = @task and label_id = any(@ids::uuid[]);
