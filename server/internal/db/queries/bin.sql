-- The bin: tasks that are deleted for 30 days, together with their subtasks.

-- name: TaskInBinOrNot :one
select project_id, parent_id, deleted_at from tasks where id = @id for no key update;

-- A task and all below it that are alive, or that have gone to the bin at one moment.
-- name: TasksTogether :many
with recursive down as (
  select t.id from tasks t where t.id = @id and t.project_id = @project
  union all
  select t.id from down join tasks t on t.project_id = @project and t.parent_id = down.id where t.deleted_at is not distinct from sqlc.narg(deleted_at)::pg_catalog.timestamptz
)
select id from down;

-- name: PutInBin :many
with gone as (update tasks set deleted_at = now() where id = any(@ids::uuid[]) returning id, version, parent_id) select id, version, parent_id from gone order by id;

-- name: IsInBin :one
select (deleted_at is not null)::boolean from tasks where id = @id;

-- name: TakeFromBin :many
with back as (
  update tasks set deleted_at = null, parent_id = case when id = @id and @to_the_top::bool then null else parent_id end where id = any(@ids::uuid[]) returning id, version
)
select id, version from back order by id;

-- The last ones first, and those of one moment together.
-- name: BinOf :many
select id, deleted_at, deleted_by from tasks
where project_id = @project and deleted_at is not null
  and (sqlc.narg(moment)::pg_catalog.timestamptz is null or deleted_at < sqlc.narg(moment) or deleted_at = sqlc.narg(moment) and id > @after::uuid)
order by deleted_at desc, id limit @most;

-- For the job purge_tasks: a task in the bin with all below it, the lowest first, because their parents would be missing to them.
-- name: TasksToPurgeNow :many
with recursive down as (
  select r.id, r.project_id from tasks r where r.id = @id and r.deleted_at is not null
  union all
  select s.id, s.project_id from down join tasks s on s.project_id = down.project_id and s.parent_id = down.id
)
select t.id, t.workspace_id, t.project_id, (p.key || '-' || t.number)::text as key, false::boolean as with_workspace
from tasks t join projects p on p.id = t.project_id
where t.id in (select id from down) and t.deleted_at is not null
  and not exists (select 1 from tasks c where c.project_id = t.project_id and c.parent_id = t.id)
limit 1000 for update of t;
