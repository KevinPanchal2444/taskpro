-- The newest first. A project that the person cannot see has no name here, only its id.
-- name: AuditLog :many
with page as materialized (
  select e.seq, e.created_at, e.kind, e.via, e.actor_id, e.project_id, e.task_id, e.person_id, e.subject_id, app.data_to_show(e.project_id, e.data)::jsonb as data from events e
  where e.workspace_id = app.workspace_id() and e.is_audit and e.seq < @before
    and (sqlc.narg(person)::uuid is null or e.actor_id = sqlc.narg(person) or e.person_id = sqlc.narg(person))
    and (@kind::text = '' or e.kind = @kind or split_part(e.kind, '.', 1) = @kind)
    and (sqlc.narg(since)::pg_catalog.timestamptz is null or e.created_at >= sqlc.narg(since))
    and (sqlc.narg(until)::pg_catalog.timestamptz is null or e.created_at < sqlc.narg(until))
  order by e.seq desc limit @most)
select page.*, a.name as actor, p.name as person, pr.key as project_key, pr.name as project, app.audit_address(page.seq) as address
from page left join people a on a.id = page.actor_id left join people p on p.id = page.person_id left join projects pr on pr.id = page.project_id
order by 1 desc;
