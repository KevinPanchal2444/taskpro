-- One's own, and what others share with people who can see the same.
-- name: Views :many
select id, project_id, owner_id, name, layout, query, shared from views order by lower(name), id;

-- name: CountOwnViews :one
select count(*) from views where owner_id = (select app.user_id());

-- name: AddView :one
insert into views (workspace_id, project_id, owner_id, name, layout, query, shared)
values (app.workspace_id(), sqlc.narg(project), app.user_id(), @name, @layout, @query, @shared) returning id;

-- name: OwnView :one
select project_id, name, layout, query, shared from views where id = @id and owner_id = (select app.user_id()) for update;

-- name: ChangeView :execrows
update views set name = @name, layout = @layout, query = @query, shared = @shared, updated_at = now() where id = @id and owner_id = (select app.user_id());

-- name: DeleteView :execrows
delete from views where id = @id and owner_id = (select app.user_id());
