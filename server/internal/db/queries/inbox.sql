-- Whoever has stopped watching a task is not switched on again.
-- name: Watch :exec
insert into task_watchers (workspace_id, project_id, task_id, user_id)
select t.workspace_id, t.project_id, t.id, @person from tasks t where t.id = @task on conflict do nothing;

-- name: WatchAsMyself :exec
insert into task_watchers (workspace_id, project_id, task_id, user_id)
select t.workspace_id, t.project_id, t.id, app.user_id() from tasks t where t.id = @task on conflict do nothing;

-- What somebody has chosen for themselves. It stays, whatever they do with the task.
-- name: ChooseWatching :exec
insert into task_watchers (workspace_id, project_id, task_id, user_id, stopped)
select t.workspace_id, t.project_id, t.id, app.user_id(), @stopped from tasks t where t.id = @task
on conflict (task_id, user_id) do update set stopped = excluded.stopped;

-- name: WatchersOf :many
select w.user_id from task_watchers w join people p on p.id = w.user_id
where w.task_id = @task and not w.stopped and p.removed_at is null order by w.user_id;

-- What is in the bin tells nothing any more. A comment is quoted as it is now.
-- name: Notifications :many
select n.id, n.kind, n.actor_id, n.project_id, n.task_id, n.tasks, n.created_at, n.read_at, c.id as comment_id,
  coalesce(left(regexp_replace(c.body, '\[@\]\(user:[0-9a-f-]+\)', '@', 'g'), 300), '')::text as quote
from notifications n left join tasks t on t.id = n.task_id
left join events e on e.workspace_id = n.workspace_id and e.seq = n.event_seq and e.kind in ('comment.created', 'comment.updated')
left join comments c on c.id = e.subject_id
where n.workspace_id = app.workspace_id() and n.user_id = app.user_id() and n.id < @before
  and (n.task_id is null or t.deleted_at is null and t.id is not null) and (not @unread::boolean or n.read_at is null)
order by n.id desc limit @most;

-- Nobody counts further than this.
-- name: CountUnread :one
select count(*) from (
  select from notifications n left join tasks t on t.id = n.task_id
  where n.workspace_id = app.workspace_id() and n.user_id = app.user_id() and n.read_at is null
    and (n.task_id is null or t.deleted_at is null and t.id is not null) limit 1000) u;

-- Those with these ids, those of a task, or all of them.
-- name: ReadNotifications :many
update notifications set read_at = now()
where workspace_id = app.workspace_id() and user_id = app.user_id() and read_at is null
  and (@everything::boolean or id = any(@ids::uuid[]) or task_id = sqlc.narg(task)::uuid) returning id, read_at;

-- Takes back what one request has marked. All of its rows have the same time.
-- name: UnreadNotifications :many
update notifications set read_at = null
where workspace_id = app.workspace_id() and user_id = app.user_id() and read_at = sqlc.arg(at)::pg_catalog.timestamptz returning id;

-- For the job fan_out.

-- name: EventsToTell :many
select seq, kind, created_at, actor_id, project_id, task_id, person_id, data from events
where workspace_id = @workspace and seq between @first and @last order by seq;

-- Two jobs about one task take turns. Otherwise both could tell the same person at the same moment.
-- name: LockTelling :exec
select pg_advisory_xact_lock(hashtextextended('tell ' || (@task::uuid)::text, 0));

-- name: AssigneeNow :one
select assignee_id from tasks where id = @task and deleted_at is null;

-- name: WatchersToTell :many
select user_id from task_watchers where task_id = @task and not stopped order by user_id;

-- Needs ActAs. The rules of the database are asked, as for a request of this person at this moment.
-- name: MayOpen :one
select (@project::uuid = any(app.projects_with('project.read', true)))::boolean;

-- name: ActAsNobody :exec
select set_config('app.user_id', '', true), set_config('app.workspace_id', '', true);

-- With together, somebody who has not yet looked at a change of this task in the five minutes before is not told again.
-- name: Tell :many
insert into notifications (workspace_id, user_id, kind, project_id, task_id, actor_id, event_seq, dedupe_key, created_at, tasks)
select @workspace, p.id, @kind, @project, sqlc.narg(task), sqlc.narg(actor), @seq::bigint, (@workspace::uuid)::text || ' ' || @seq::bigint, sqlc.arg(at)::pg_catalog.timestamptz, @tasks
from unnest(@people::uuid[]) p (id)
where not @together::boolean or not exists (
  select from notifications n where n.user_id = p.id and n.task_id = sqlc.narg(task) and n.kind in ('commented', 'status_changed')
    and n.created_at > sqlc.arg(at)::pg_catalog.timestamptz - interval '5 minutes' and (n.read_at is null or n.read_at > sqlc.arg(at)::pg_catalog.timestamptz))
on conflict do nothing returning id, user_id;
