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

-- Whoever is told must see the project in which the task is now, which can be another one than that of the event.
-- name: EventsToTell :many
select e.seq, e.kind, e.created_at, e.actor_id, e.project_id, t.project_id as now_in, e.task_id, e.person_id, e.data
from events e left join tasks t on t.id = e.task_id
where e.workspace_id = @workspace and e.seq between @first and @last order by e.seq;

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

-- name: MailSettings :one
select app.mail_wanted(s.settings, 'mentioned')::boolean as mentioned, app.mail_wanted(s.settings, 'assigned')::boolean as assigned,
  app.mail_wanted(s.settings, 'commented')::boolean as commented, app.mail_wanted(s.settings, 'status_changed')::boolean as status_changed,
  app.mail_wanted(s.settings, 'reminders')::boolean as reminders, app.mail_wanted(s.settings, 'added_to_project')::boolean as added_to_project
from (select 1) one left join notification_settings s on s.workspace_id = app.workspace_id() and s.user_id = app.user_id();

-- name: SaveMailSettings :exec
insert into notification_settings (workspace_id, user_id, settings) values (app.workspace_id(), app.user_id(), jsonb_build_object('mail', @mail::jsonb))
on conflict (workspace_id, user_id) do update set settings = notification_settings.settings || excluded.settings, updated_at = now();

-- Marks what is about to be mailed, and answers one entry for each mail: the newest one in it. As soon as something that
-- somebody wants by mail is old enough, all their unread news in that workspace go along. What nobody wants by mail is
-- marked too when it is old, so that it is not looked at again each time.
-- name: TakeUnread :many
with unread as (
  select n.id, n.workspace_id, n.user_id, n.created_at <= @before as is_old, app.mail_wanted(s.settings, n.kind) as wanted
  from notifications n left join notification_settings s on s.workspace_id = n.workspace_id and s.user_id = n.user_id
  where n.read_at is null and n.emailed_at is null
), taken as (
  update notifications n set emailed_at = sqlc.arg(now)::pg_catalog.timestamptz from unread u
  where u.id = n.id and n.read_at is null and n.emailed_at is null
    and (u.is_old or (u.workspace_id, u.user_id) in (select workspace_id, user_id from unread where is_old and wanted))
  returning n.id, n.workspace_id, n.user_id, u.wanted
)
select distinct on (workspace_id, user_id) id from taken where wanted order by workspace_id, user_id, id desc;

-- name: MailForNews :one
select n.workspace_id, n.user_id, n.emailed_at, u.email, u.locale, w.name as workspace, w.slug, (case
    when u.deactivated_at is not null or u.deleted_at is not null then 'person gone'
    when w.deleted_at is not null then 'workspace gone'
    else '' end)::text as not_needed
from notifications n join auth.users u on u.id = n.user_id join workspaces w on w.id = n.workspace_id
where n.id = $1;

-- What a mail tells, as it is now: nothing that was read meanwhile, that the person may not see any more, or that they do not
-- want by mail any more. Needs ActAs.
-- name: News :many
select n.kind, n.tasks, coalesce(a.name, '')::text as person, coalesce(p.key || '-' || t.number, '')::text as key, coalesce(t.title, '')::text as title,
  p.name as project, coalesce(s.name, '')::text as status, coalesce(left(regexp_replace(c.body, '\[@\]\(user:[0-9a-f-]+\)', '@', 'g'), 300), '')::text as quote
from notifications n join projects p on p.id = n.project_id left join auth.users a on a.id = n.actor_id
left join tasks t on t.id = n.task_id left join statuses s on s.id = t.status_id
left join events e on e.workspace_id = n.workspace_id and e.seq = n.event_seq and e.kind in ('comment.created', 'comment.updated')
left join comments c on c.id = e.subject_id
left join notification_settings o on o.workspace_id = n.workspace_id and o.user_id = n.user_id
where n.workspace_id = @workspace and n.user_id = @person and n.emailed_at = @at and n.read_at is null and app.mail_wanted(o.settings, n.kind)
  and n.project_id = any (app.projects_with('project.read', true))
  and (n.task_id is null or t.deleted_at is null and (n.kind not in ('due_soon', 'overdue') or t.completed_at is null))
order by n.id desc limit @most;

-- name: TimeZones :many
select distinct timezone from auth.users where deactivated_at is null and deleted_at is null;

-- Open tasks that are due on the day after, once for each day on which a task is due, and those whose day has passed, once in
-- each week after it. A zone and the day that it is there stand at the same place of the two lists.
-- name: Reminders :many
select r.workspace_id, r.user_id, r.project_id, r.task_id, r.kind::text as kind, r.key::text as key from (
  select t.workspace_id, u.id as user_id, t.project_id, t.id as task_id, t.due_date,
    case when t.due_date > d.day then 'due_soon' else 'overdue' end as kind,
    concat_ws(' ', t.id, t.due_date, case when t.due_date < d.day then 'week ' || (d.day - t.due_date - 1) / 7 end) as key
  from (select unnest(@zones::text[]) as zone, unnest(@days::text[])::date as day) d
  join auth.users u on u.timezone = d.zone and u.deactivated_at is null and u.deleted_at is null
  join workspace_members m on m.user_id = u.id and m.removed_at is null join workspaces w on w.id = m.workspace_id and w.deleted_at is null
  join tasks t on t.workspace_id = m.workspace_id and t.assignee_id = u.id and t.deleted_at is null and t.completed_at is null
    and (t.due_date = d.day + 1 or t.due_date < d.day)
  join projects p on p.id = t.project_id and p.archived_at is null and p.deleted_at is null
) r where not exists (select from notifications n where n.user_id = r.user_id and n.dedupe_key = r.key)
order by r.workspace_id, r.user_id, r.due_date, r.task_id;

-- name: Remind :many
insert into notifications (workspace_id, user_id, kind, project_id, task_id, dedupe_key, created_at)
values (@workspace, @person, @kind, @project, @task, @key, sqlc.arg(now)::pg_catalog.timestamptz) on conflict do nothing returning id;
