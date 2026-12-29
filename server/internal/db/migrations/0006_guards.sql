-- +goose Up
-- +goose StatementBegin

-- The guards of tasks ran for every row and worked out all projects of the person each time. A task with 2,000 subtasks
-- could not be deleted in a workspace with 300 projects. This one asks once for each statement. It groups instead of
-- joining, because its plan is kept from an edit of one task and must also be good for thousands.
create function app.guard_tasks() returns trigger
  language plpgsql set search_path = ''
  as $$
  begin
    if current_user <> 'taskpro_app' then return null; end if;
    if exists (
      select 1 from (select id, project_id, deleted_at from was union all select id, project_id, deleted_at from becomes) both_sides
      group by id having (count(deleted_at) = 1 or min(deleted_at) <> max(deleted_at))
        and bool_or(project_id <> all ((select app.projects_with('tasks.delete'))::uuid[]))) then     -- moved and binned at once
      raise exception 'needs tasks.delete' using errcode = '42501';
    end if;
    if exists (
      select 1 from (select id, project_id, false as is_new from was union all select id, project_id, true from becomes) both_sides
      group by id having count(distinct project_id) > 1
        and bool_or(is_new and project_id <> all ((select app.projects_with('tasks.create'))::uuid[]))) then
      raise exception 'needs tasks.create' using errcode = '42501';
    end if;
    return null;
  end $$;
drop trigger guard_delete on tasks;
drop trigger guard_move on tasks;
create trigger guard_tasks after update on tasks referencing old table as was new table as becomes
  for each statement execute function app.guard_tasks();

-- As with comments: a task that was sent with an Idempotency-Key stands in the stored answer too, for a day. Its text goes
-- from there when the task is gone for good.
create function app.forget_task() returns trigger
  language plpgsql security definer set search_path = ''
  as $$
  begin
    update public.idempotency_keys set response_body = jsonb_set(jsonb_set(response_body, '{Body,title}', '""'), '{Body,description}', '""')
      where user_id = old.created_by and response_body #>> '{Body,id}' = old.id::text;
    return null;
  end $$;
-- For this and for forget_comment, which would otherwise read all answers of a person. The table holds one day, so making the
-- index takes a moment.
create index idempotency_keys_made on idempotency_keys (user_id, (response_body #>> '{Body,id}'));
create trigger forget_task after delete on tasks for each row execute function app.forget_task();

revoke execute on function app.guard_tasks(), app.forget_task() from public;
grant execute on function app.guard_tasks(), app.forget_task() to taskpro_app, taskpro_worker;

-- +goose StatementEnd
