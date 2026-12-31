-- The project whose permissions decide about a task. No row if the person cannot see it.
-- name: ProjectOfTask :one
select project_id from tasks where id = @id;

-- An old key keeps working after a task has moved to another project.
-- name: TaskByKey :one
select t.id from tasks t join projects p on p.id = t.project_id where p.key = @key::text and t.number = @number::int
union all
select a.task_id from task_aliases a where a.workspace_id = app.workspace_id() and a.alias = @key::text || '-' || (@number::int)::text
limit 1;

-- The lines of a list and the fields of a single task. Those that the person cannot see are missing.
-- name: TasksByID :many
select t.id, p.key, t.project_id, t.number, t.type_id, t.status_id, t.parent_id, t.title, t.priority, t.assignee_id, t.start_date, t.due_date, t.rank,
  t.version, t.created_by, t.external_author, t.created_at, t.updated_at, t.completed_at, t.deleted_at,
  -- Values of fields that the project no longer uses, or that are archived, stay stored and are not shown. Mostly there are none, and nothing has to be put together.
  case when t.custom - shown.ids = '{}' then t.custom
    else (select coalesce(jsonb_object_agg(v.key, v.value), '{}') from jsonb_each(t.custom) v where v.key = any(shown.ids)) end::jsonb as custom,
  array(select l.label_id from task_labels l where l.task_id = t.id order by l.label_id)::uuid[] as label_ids,
  (select count(*) from comments c where c.task_id = t.id) as comments,
  (select count(*) from files f where f.task_id = t.id and f.deleted_at is null) as files,
  below.all_of_them as subtasks, below.done as subtasks_done, blocking.ids::uuid[] as blocked_by, blocking.open::bool as blocked
-- Beginning with the ids. With "id = any" the database sometimes searched for them in every project, one after the other.
from (select id, min(place) as place from unnest(@ids::uuid[]) with ordinality as asked (id, place) group by id) asked join tasks t on t.id = asked.id join projects p on p.id = t.project_id
cross join lateral (
  select coalesce(array_agg(f.id::text), '{}') as ids from project_fields pf join custom_fields f on f.id = pf.field_id
  where pf.project_id = t.project_id and f.archived_at is null
) shown
cross join lateral (
  select count(*) as all_of_them, count(s.completed_at) as done from tasks s where s.project_id = t.project_id and s.parent_id = t.id and s.deleted_at is null
) below
cross join lateral (
  select coalesce(array_agg(l.from_task_id order by l.from_task_id), '{}') as ids, coalesce(bool_or(b.id is not null and b.deleted_at is null and b.completed_at is null), false) as open
  from task_links l left join tasks b on b.id = l.from_task_id where l.to_task_id = t.id and l.kind = 'blocks'
) blocking
order by asked.place;

-- name: DescriptionOf :one
select description from tasks where id = @id;

-- name: SubtasksOf :many
select id from tasks where project_id = @project and parent_id = @parent and deleted_at is null order by rank, id limit 200;

-- One change after another where they need a new number, a place in the manual order or a place in the tree.
-- name: LockProject :exec
select pg_advisory_xact_lock(hashtextextended((@project::uuid)::text, 0));

-- name: TakeTaskNumber :one
select app.take_task_numbers(@project, 1)::int;

-- name: LastRank :one
select rank from tasks where project_id = @project and deleted_at is null and id <> @without order by rank desc, id desc limit 1;

-- name: DefaultType :one
select id from task_types where is_default;

-- name: IsType :one
select exists (select 1 from task_types where id = @id and archived_at is null);

-- name: CreateTask :one
insert into tasks (workspace_id, project_id, number, type_id, status_id, parent_id, title, description, priority, assignee_id, start_date, due_date, rank, custom, created_by)
values (app.workspace_id(), @project, @number, @type, @status, @parent, @title, @description, @priority, @assignee, @start_date, @due_date, @rank, @custom, app.user_id())
returning id;

-- Without the key, because whoever links two tasks or writes a comment holds only that, and would wait for nothing.
-- name: TaskToChange :one
select project_id, type_id, status_id, parent_id, title, description, priority, assignee_id, start_date, due_date, rank, version, custom
from tasks where id = @id and deleted_at is null for no key update;

-- What a request for many tasks must know before it locks anything.
-- name: TasksToChange :many
select t.id, t.project_id, t.parent_id, (p.key || '-' || t.number)::text as key from tasks t join projects p on p.id = t.project_id where t.id = any(@ids::uuid[]) order by t.id;

-- name: ChangeTask :one
update tasks set type_id = @type_id, status_id = @status_id, parent_id = @parent_id, title = @title, description = @description, priority = @priority,
  assignee_id = @assignee_id, start_date = @start_date, due_date = @due_date, custom = @custom
where id = @id returning version;

-- What has become of a task since a version: one line for each later edit.
-- name: EditsSince :many
select subject_version::int as version, data from events where task_id = @task and subject_version > @version::int;

-- Whether somebody could open the project: as one of its people, or because it is open to the workspace.
-- name: SeesProject :one
select exists (
  select 1 from projects p join people pe on pe.id = @person left join project_members pm on pm.project_id = p.id and pm.user_id = pe.id
  where p.id = @project and pe.removed_at is null and (pm.user_id is not null or p.visibility = 'workspace' and pe.role <> 'guest'));

-- The task and all above it. The limit only guards against a loop, which cannot exist.
-- name: TasksAbove :many
with recursive up as (
  select t.id, t.parent_id, 1 as step from tasks t where t.id = @id and t.project_id = @project and t.deleted_at is null
  union all
  select t.id, t.parent_id, up.step + 1 from up join tasks t on t.project_id = @project and t.id = up.parent_id where up.step < 10
)
select id from up;

-- How many levels a task has with everything below it.
-- name: LevelsBelow :one
with recursive down as (
  select t.id, 1 as step from tasks t where t.id = @id and t.project_id = @project
  union all
  select t.id, down.step + 1 from down join tasks t on t.project_id = @project and t.parent_id = down.id where down.step < 10
)
select coalesce(max(step), 1)::int from down;

-- The place of a task in the manual order, if it is a neighbour that counts: in the project, not in the bin, and in the
-- column if one is meant.
-- name: PlaceOf :one
select rank from tasks where id = @id and project_id = @project and deleted_at is null and (sqlc.narg(status)::uuid is null or status_id = sqlc.narg(status));

-- name: TaskAfter :one
select id, rank from tasks where project_id = @project and deleted_at is null and id <> @without and (rank, id) > (@rank::text, @id::uuid)
order by rank, id limit 1;

-- name: TaskBefore :one
select id, rank from tasks where project_id = @project and deleted_at is null and id <> @without and (rank, id) < (@rank::text, @id::uuid)
order by rank desc, id desc limit 1;

-- name: MoveTask :one
update tasks set status_id = @status, rank = @rank where id = @id returning version;

-- Also those in the bin, because they can come back.
-- name: TasksInOrder :many
select id from tasks where project_id = @project order by rank, id;

-- For a statement that touches many tasks without being an edit of them: their versions stay.
-- name: NotAnEdit :exec
select set_config('app.not_an_edit', case when @is_on::bool then 'on' else 'off' end, true);

-- name: SpreadTasks :exec
update tasks t set rank = n.rank from (select unnest(@ids::uuid[]) as id, unnest(@ranks::text[]) as rank) n where t.id = n.id and t.rank <> n.rank;

-- For moving to another project. Those in the bin go along, because a task cannot have its parent in another project.
-- name: TasksToTransfer :many
with recursive down as (
  select t.id from tasks t where t.id = @id and t.project_id = @project
  union all
  select t.id from down join tasks t on t.project_id = @project and t.parent_id = down.id
)
select t.id, t.status_id, t.parent_id, ((select p.key from projects p where p.id = @project) || '-' || t.number)::text as key
from tasks t where t.id in (select id from down) order by t.rank, t.id for update of t;

-- One statement, because a task and its subtasks are never in two projects. Comments, files, labels and links follow by themselves.
-- name: TransferTasks :many
with moved as (
  update tasks t set project_id = @project, number = n.number, status_id = n.status, rank = n.rank, parent_id = case when t.id <> @root then t.parent_id end
  from (select unnest(@ids::uuid[]) as id, unnest(@numbers::int[]) as number, unnest(@statuses::uuid[]) as status, unnest(@ranks::text[]) as rank) n
  where t.id = n.id returning t.id, t.version, t.number
)
select m.id, m.version, ((select p.key from projects p where p.id = @project) || '-' || m.number)::text as key from moved m;

-- name: TakeTaskNumbers :one
select app.take_task_numbers(@project, @how_many)::int;

-- An older task can have this one already, if its project was deleted for good and a new one got the same key.
-- name: KeepOldKeys :exec
insert into task_aliases (workspace_id, alias, project_id, task_id)
select app.workspace_id(), unnest(@keys::text[]), @project, unnest(@ids::uuid[]) on conflict do nothing;

-- What moving these tasks to a project would change, before anybody does it.
-- name: BeforeTransfer :many
with recursive down as (
  select t.id, t.project_id, t.status_id, t.custom from tasks t where t.id = any(@ids::uuid[]) and t.project_id <> @project and t.deleted_at is null
  union
  select t.id, t.project_id, t.status_id, t.custom from down join tasks t on t.project_id = down.project_id and t.parent_id = down.id and t.deleted_at is null
)
select d.id, d.project_id, d.status_id, array(
  select pf.field_id from project_fields pf join custom_fields f on f.id = pf.field_id
  where pf.project_id = d.project_id and f.archived_at is null and d.custom ? pf.field_id::text
    and not exists (select from project_fields o where o.project_id = @project and o.field_id = pf.field_id))::uuid[] as hidden_fields
from down d order by d.id;

-- Those who see one of these projects and not the other one, and whether the tasks concern them: they are assigned to one,
-- watch it, or are named in a text of it.
-- name: PeopleBeforeTransfer :many
with sees as (
  select p.id as project_id, pe.id as user_id from projects p cross join people pe left join project_members pm on pm.project_id = p.id and pm.user_id = pe.id
  where p.id = any(@froms::uuid[] || @project::uuid) and pe.removed_at is null and (pm.user_id is not null or p.visibility = 'workspace' and pe.role <> 'guest')
), named as (
  select regexp_matches(x.text, '\[@\]\(user:([0-9a-f-]{36})\)', 'g') as id from (
    select t.description as text from tasks t where t.id = any(@tasks::uuid[]) union all select c.body from comments c where c.task_id = any(@tasks::uuid[])) x
), concerned as (
  select t.assignee_id::text as id from tasks t where t.id = any(@tasks::uuid[])
  union select w.user_id::text from task_watchers w where w.task_id = any(@tasks::uuid[]) and not w.stopped
  union select n.id[1] from named n
)
select l.user_id::uuid as user_id, exists (select from concerned c where c.id = l.user_id::text) as concerned
from (select a.user_id from sees a where a.project_id <> @project::uuid except select b.user_id from sees b where b.project_id = @project::uuid) l order by 2 desc, 1;
