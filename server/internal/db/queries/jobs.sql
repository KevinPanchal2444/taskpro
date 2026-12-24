-- name: MailForToken :one
-- Each of these queries says in not_needed why nobody needs the mail any more; empty if somebody does. The log shows these words.
select u.email, u.locale, t.new_email, t.expires_at, (case
    when t.purpose <> sqlc.arg(purpose) then 'other purpose'
    when t.used_at is not null then 'used'
    when t.expires_at <= now() then 'ended'
    when u.deactivated_at is not null or u.deleted_at is not null then 'person gone'
    when u.email = t.new_email then 'address changed' -- nothing is left to confirm or to stop
    else '' end)::text as not_needed
from auth.email_tokens t join auth.users u on u.id = t.user_id where t.id = sqlc.arg(id);

-- name: MailForInvitation :one
select i.email, u.locale, u.name as person, w.name as workspace, coalesce(p.name, '')::text as project, i.expires_at, (case
    when i.accepted_at is not null then 'used'
    when i.cancelled_at is not null then 'cancelled'
    when i.expires_at <= now() then 'ended'
    when u.deactivated_at is not null or u.deleted_at is not null then 'person gone'
    when w.deleted_at is not null then 'workspace gone'
    when p.deleted_at is not null then 'project gone'
    else '' end)::text as not_needed
from invitations i join auth.users u on u.id = i.invited_by join workspaces w on w.id = i.workspace_id left join projects p on p.id = i.project_id
where i.id = $1;

-- name: MailForUser :one
select email, locale, (case when deactivated_at is not null or deleted_at is not null then 'person gone' else '' end)::text as not_needed
from auth.users where id = $1;

-- name: MailState :one
-- The mail server had no part in the end of a job with the outcome 'not needed', and no fault in one with 'refused'.
with mails as (select state, finalized_at, coalesce(metadata->>'outcome', '') as outcome, errors[cardinality(errors)] as fault from river.river_job where kind = 'send_mail')
select count(*) filter (where finalized_at is null) as waiting, count(*) filter (where state in ('cancelled', 'discarded')) as failed,
  max(finalized_at) filter (where state = 'completed' and outcome = '')::timestamptz as last_done,
  max((fault->>'at')::timestamptz) filter (where outcome <> 'refused')::timestamptz as last_fault_at,
  coalesce((array_agg(fault->>'error' order by fault->>'at' desc) filter (where fault is not null and outcome <> 'refused'))[1], '')::text as last_fault
from mails;

-- name: QueueState :many
-- Waiting is every job that has not begun, also the next try of one that failed. Only one whose time has come can be late.
select q.name::text as queue, count(j.id) as waiting,
  coalesce(extract(epoch from now() - min(j.scheduled_at) filter (where j.scheduled_at <= now())), 0)::float8 as oldest_seconds
from unnest(array['now', 'default', 'slow']) as q(name) left join river.river_job j on j.queue = q.name and j.state in ('available', 'pending', 'retryable', 'scheduled')
group by 1;
