-- +goose Up
-- +goose StatementBegin

alter table webhook_deliveries
  add column event_kind text not null default '',           -- whoever sees the webhook may not see every event
  add column next_at    timestamptz not null default now(); -- when a waiting one is sent, or sent again
create index webhook_deliveries_due on webhook_deliveries (webhook_id, next_at) where state = 'waiting';
create index webhook_deliveries_newest on webhook_deliveries (webhook_id, created_at desc);
grant update (next_at) on webhook_deliveries to taskpro_app;

-- What a webhook may hear of: everything in its project, or everything in projects that are open to the workspace.
create function app.webhook_sees(hook_project uuid, project uuid) returns boolean
  language sql stable security definer set search_path = ''
  as $$
    select exists (select 1 from public.projects p where p.id = project and p.deleted_at is null
      and case when hook_project is null then p.visibility = 'workspace' else p.id = hook_project end)
  $$;

-- Whether a webhook may hear of an event now. It is asked when something happens, and again when the message is sent.
create function app.webhook_hears(hook uuid, hook_project uuid, e public.events) returns boolean
  language sql stable security definer set search_path = ''
  as $$
    select case
      when e.kind = 'webhook.tested' then e.subject_id = hook
      when e.kind like 'member.%' then hook_project is null
      -- a link names a second task, which has to be as visible as the first
      when e.kind in ('task.linked', 'task.unlinked') then app.webhook_sees(hook_project, e.project_id) and exists (select 1 from public.tasks t
        where t.id = (e.data ->> 'other_task_id')::uuid and app.webhook_sees(hook_project, t.project_id))
      else e.audience = 'project' and app.webhook_sees(hook_project, e.project_id) end
  $$;

-- Whether a change has to ask note_deliveries. Requests may not see all webhooks, so both need functions.
create function app.has_webhooks(workspace uuid) returns boolean
  language sql stable security definer set search_path = ''
  as $$ select exists (select 1 from public.webhooks w where w.workspace_id = workspace and w.enabled) $$;

-- Writes down which webhooks are told of some events, in the transaction of the change.
create function app.note_deliveries(workspace uuid, first bigint, last bigint) returns void
  language sql security definer set search_path = ''
  as $$
    insert into public.webhook_deliveries (workspace_id, webhook_id, event_seq, event_kind, state)
    select e.workspace_id, w.id, e.seq, e.kind, 'waiting'
    from public.events e join public.webhooks w on w.workspace_id = e.workspace_id
    where e.workspace_id = workspace and e.seq between first and last and e.created_at = now()   -- only what this transaction has written
      and (e.kind = 'webhook.tested' or w.enabled and e.kind = any (w.event_kinds)) and app.webhook_hears(w.id, w.project_id, e)
    on conflict do nothing
  $$;

revoke execute on function app.webhook_sees(uuid, uuid), app.webhook_hears(uuid, uuid, public.events), app.has_webhooks(uuid), app.note_deliveries(uuid, bigint, bigint) from public;
grant execute on function app.has_webhooks(uuid), app.note_deliveries(uuid, bigint, bigint) to taskpro_app, taskpro_auth, taskpro_worker;
grant execute on function app.webhook_sees(uuid, uuid), app.webhook_hears(uuid, uuid, public.events) to taskpro_worker;

-- +goose StatementEnd
