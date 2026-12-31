-- Guests get those of their projects.
-- name: Fields :many
select id, name, kind, options, archived_at from custom_fields order by lower(name), id;

-- name: FieldToChange :one
select name, kind, options, archived_at from custom_fields where id = @id for update;

-- name: AddField :one
insert into custom_fields (workspace_id, name, kind, options) values (app.workspace_id(), @name, @kind, @options) returning id;

-- name: ChangeField :execrows
update custom_fields set name = @name, options = @options, archived_at = case when @archived::boolean then coalesce(archived_at, now()) end where id = @id;

-- The fields of a project in their order. Values of others stay stored and are not shown.
-- name: FieldsOf :many
select f.id, f.name, f.kind, f.options, f.archived_at, pf.position, pf.required
from project_fields pf join custom_fields f on f.id = pf.field_id where pf.project_id = @project order by pf.position, f.id;

-- name: UseField :exec
insert into project_fields (workspace_id, project_id, field_id, position, required) values (app.workspace_id(), @project, @field, @position, @required)
on conflict (project_id, field_id) do update set position = excluded.position, required = excluded.required;

-- name: DropField :execrows
delete from project_fields where project_id = @project and field_id = @field;

-- name: IsField :one
select exists (select from custom_fields where id = @id and archived_at is null);
