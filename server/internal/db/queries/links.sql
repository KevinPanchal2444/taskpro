-- The rules leave out every link whose other end the person cannot see.
-- name: LinksOf :many
select id, kind, from_task_id, to_task_id from task_links where from_task_id = @task or to_task_id = @task order by id;

-- The project whose permissions are asked first. The other end counts too, see tasks.Link.
-- name: ProjectOfLink :one
select from_project_id from task_links where id = @id;

-- name: LinkEnds :many
select t.id, t.project_id, (p.key || '-' || t.number)::text as key from tasks t join projects p on p.id = t.project_id
where t.id = any(@ids::uuid[]) and t.deleted_at is null;

-- name: AddLink :one
insert into task_links (workspace_id, from_project_id, from_task_id, to_project_id, to_task_id, kind, created_by)
values (app.workspace_id(), @from_project, @from_task, @to_project, @to_task, @kind, app.user_id()) returning id;

-- name: LinkToRemove :one
select l.kind, l.from_project_id, l.from_task_id, l.to_project_id, l.to_task_id, (p.key || '-' || f.number)::text as from_key, (q.key || '-' || t.number)::text as to_key
from task_links l join tasks f on f.id = l.from_task_id join projects p on p.id = f.project_id join tasks t on t.id = l.to_task_id join projects q on q.id = t.project_id
where l.id = @id;

-- name: RemoveLink :execrows
delete from task_links where id = @id;
