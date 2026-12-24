-- name: MailForToken :one
-- With the same address in both places the change is done: nothing is left to confirm or to stop.
select u.email, u.locale, t.new_email, t.expires_at from auth.email_tokens t join auth.users u on u.id = t.user_id
where t.id = $1 and t.purpose = $2 and t.used_at is null and t.expires_at > now() and u.deactivated_at is null and u.deleted_at is null
  and u.email is distinct from t.new_email;

-- name: MailForInvitation :one
select i.email, u.locale, u.name as person, w.name as workspace, coalesce(p.name, '')::text as project, i.expires_at
from invitations i join auth.users u on u.id = i.invited_by join workspaces w on w.id = i.workspace_id left join projects p on p.id = i.project_id
where i.id = $1 and i.accepted_at is null and i.cancelled_at is null and i.expires_at > now()
  and u.deactivated_at is null and u.deleted_at is null and w.deleted_at is null and p.deleted_at is null;

-- name: MailForUser :one
select email, locale from auth.users where id = $1 and deactivated_at is null and deleted_at is null;

-- name: MailState :one
with mails as (select state, finalized_at, errors[cardinality(errors)] as fault from river.river_job where kind = 'send_mail')
select count(*) filter (where finalized_at is null) as waiting, count(*) filter (where state in ('cancelled', 'discarded')) as failed,
  max(finalized_at) filter (where state = 'completed')::timestamptz as last_done, max((fault->>'at')::timestamptz)::timestamptz as last_fault_at,
  coalesce((array_agg(fault->>'error' order by fault->>'at' desc) filter (where fault is not null))[1], '')::text as last_fault
from mails;
