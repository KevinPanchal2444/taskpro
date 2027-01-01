-- Webhooks: addresses that are told what happens. Who may see one is a rule of the table.

-- Those of one project, or without a project those of the whole workspace.
-- name: Webhooks :many
select w.id, w.project_id, w.url, w.event_kinds, w.enabled, w.failing_since, w.created_by, w.created_at from webhooks w
where w.workspace_id = app.workspace_id() and w.project_id is not distinct from sqlc.narg(project_id)::uuid order by w.created_at, w.id;

-- name: WebhookToChange :one
select id, project_id, url, event_kinds, enabled from webhooks where id = @id and workspace_id = app.workspace_id() for no key update;

-- name: WebhookToSee :one
select project_id, enabled from webhooks where id = @id and workspace_id = app.workspace_id();

-- name: AddWebhook :exec
insert into webhooks (id, workspace_id, project_id, url, secret_sealed, event_kinds, created_by)
values (@id, app.workspace_id(), sqlc.narg(project_id), @url, @secret_sealed, @event_kinds, app.user_id());

-- A webhook that is switched on again begins without its old faults.
-- name: ChangeWebhook :exec
update webhooks set url = @url, event_kinds = @event_kinds, enabled = @enabled,
  failing_since = case when @enabled and enabled then failing_since end, updated_at = now() where id = @id;

-- name: ReplaceWebhookSecret :exec
select app.replace_webhook_secret(@id::uuid, @secret_sealed::bytea);

-- name: DeleteWebhook :exec
delete from webhooks where id = @id;

-- name: NoteDeliveries :exec
select app.note_deliveries(@workspace_id::uuid, @first::bigint, @last::bigint);

-- name: DeliveriesOf :many
select d.id, d.event_kind, d.state, d.attempts, d.response_status, d.problem, d.created_at, d.finished_at, d.next_at
from webhook_deliveries d where d.webhook_id = @webhook_id order by d.created_at desc, d.id desc limit 50;

-- name: SendAgain :execrows
update webhook_deliveries set state = 'waiting', finished_at = null, next_at = now()
where id = @id and webhook_id = @webhook_id and state <> 'waiting';

-- What waits for a webhook that is switched off. A test is sent all the same.
-- name: EndWaiting :exec
update webhook_deliveries set state = 'failed', problem = 'off', finished_at = now() where webhook_id = @webhook_id and state = 'waiting' and event_kind <> 'webhook.tested';

-- From here on for the sender, which sees all workspaces.

-- What can begin now. busy has the webhook of each attempt that is under way. One webhook gets five places, or only one if
-- its receiver does not answer, and one workspace gets ten. Whoever has the fewest comes first, and then whose turn it is.
-- name: DueDeliveries :many
with busy as (
  select w.id, w.workspace_id, count(*) as n from unnest(@busy::uuid[]) as b (id) join webhooks w on w.id = b.id group by w.id
), next as (
  select d.id, w.id as webhook_id, coalesce((select sum(b.n) from busy b where b.workspace_id = w.workspace_id), 0)
    + row_number() over (partition by w.workspace_id order by d.place, w.turn_at, d.id) as place, w.turn_at
  from webhooks w left join busy b on b.id = w.id cross join lateral (
    select x.id, coalesce(b.n, 0) + row_number() over (order by x.next_at, x.id) as place from webhook_deliveries x
    where x.webhook_id = w.id and x.state = 'waiting' and x.next_at <= @now::pg_catalog.timestamptz order by x.next_at, x.id
    limit greatest(0, case when w.failing_since is null then 5 else 1 end - coalesce(b.n, 0))
  ) d
)
select id, webhook_id from next where place <= 10 order by place, turn_at, id limit @most;

-- Nobody else takes it until the time is over, also not after a crash.
-- name: TakeDelivery :one
with taken as (
  update webhook_deliveries x set next_at = @until::pg_catalog.timestamptz where x.id = @id and x.state = 'waiting' and x.next_at <= @now::pg_catalog.timestamptz
  returning x.id, x.workspace_id, x.webhook_id, x.event_seq, x.event_kind, x.attempts
)
select t.id, t.workspace_id, t.webhook_id, t.event_kind, t.attempts, w.url, w.project_id as of_project, w.secret_sealed,
  (case when w.old_secret_until > @now::pg_catalog.timestamptz then w.old_secret_sealed end)::bytea as old_secret_sealed,
  (w.enabled or t.event_kind = 'webhook.tested')::bool as enabled,
  coalesce(s.deleted_at is null and app.webhook_hears(w.id, w.project_id, e), false)::bool as visible, -- false too if the event is deleted
  t.event_seq as seq, coalesce(e.created_at, now())::pg_catalog.timestamptz as created_at, e.actor_id, coalesce(e.via, '')::text as via,
  e.project_id, e.task_id, e.person_id, e.subject_id, coalesce(e.data, '{}')::jsonb as data
from taken t join webhooks w on w.id = t.webhook_id join workspaces s on s.id = t.workspace_id
left join events e on e.workspace_id = t.workspace_id and e.seq = t.event_seq;

-- The task as it is now, if the webhook may see the project in which it is now.
-- name: TaskForWebhook :one
select t.id, (p.key || '-' || t.number)::text as key, t.project_id, t.title, t.type_id, t.status_id, s.category, t.priority, t.assignee_id, t.parent_id,
  t.start_date, t.due_date, t.custom, t.version, t.created_by, t.created_at, t.updated_at, t.completed_at, t.deleted_at,
  array(select l.label_id from task_labels l where l.task_id = t.id order by l.label_id)::uuid[] as labels
from tasks t join projects p on p.id = t.project_id join statuses s on s.id = t.status_id
where t.id = @id and app.webhook_sees(sqlc.narg(of_project)::uuid, t.project_id);

-- Before its deliveries, as deleting does. Otherwise the two could wait for each other.
-- name: LockWebhook :one
update webhooks set turn_at = @turn_at::pg_catalog.timestamptz where id = @id returning id, project_id, url, event_kinds, enabled;

-- name: DeliverySent :exec
with done as (
  update webhook_deliveries x set state = 'sent', attempts = x.attempts + 1, response_status = @status::int, problem = null, finished_at = @now::pg_catalog.timestamptz where x.id = @id
  returning x.webhook_id
)
update webhooks w set failing_since = null from done where w.id = done.webhook_id and w.failing_since is not null;

-- name: DeliveryFailed :exec
update webhook_deliveries set state = @state, attempts = attempts + @tried::int, response_status = sqlc.narg(status)::int, problem = @problem,
  next_at = coalesce(sqlc.narg(next_at), next_at), finished_at = sqlc.narg(finished_at) where id = @id;

-- Gives back true if it has just been switched off, because nothing has arrived for so long. No stronger lock: a change that
-- writes down deliveries needs the webhook too, and may have the counter for which the sender waits next.
-- name: WebhookFailed :one
with was as (select x.id, x.enabled from webhooks x where x.id = @id for no key update)
update webhooks w set failing_since = coalesce(w.failing_since, @now::pg_catalog.timestamptz), enabled = w.enabled and coalesce(w.failing_since, @now::pg_catalog.timestamptz) > @since::pg_catalog.timestamptz
from was where w.id = was.id returning (was.enabled and not w.enabled)::bool as is_off;

-- name: MailForWebhook :one
select w.created_by, w.workspace_id, w.project_id, u.email, u.locale, s.name as workspace, s.slug, coalesce((select p.key from projects p where p.id = w.project_id), '')::text as project_key, w.url,
  (case when u.deactivated_at is not null or u.deleted_at is not null or m.removed_at is not null then 'person gone' when w.enabled then 'on again' else '' end)::text as not_needed
from webhooks w join workspaces s on s.id = w.workspace_id join auth.users u on u.id = w.created_by
join workspace_members m on m.workspace_id = w.workspace_id and m.user_id = w.created_by where w.id = @id;
