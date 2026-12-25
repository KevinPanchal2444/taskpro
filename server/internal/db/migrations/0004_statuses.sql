-- +goose Up
-- +goose StatementBegin

-- As before, but the category stays locked until the task is written. Otherwise a status could become "done" between
-- the look at it and the end of the transaction, and this task would count wrong for ever. The lock needs the owner's rights.
create or replace function app.task_before_write() returns trigger
  language plpgsql security definer set search_path = ''
  as $$
  declare category text;
  begin
    if tg_op = 'UPDATE' and current_setting('app.not_an_edit', true) is distinct from 'on' then
      new.version := old.version + 1;
      new.updated_at := now();
    end if;
    if tg_op = 'INSERT' or new.status_id is distinct from old.status_id then
      select s.category into category from public.statuses s where s.id = new.status_id for share;
      new.completed_at := case when category in ('done', 'cancelled') then coalesce(new.completed_at, now()) end;
    end if;
    return new;
  end $$;

-- The tasks of a status that gets another category count as done from now on, or no longer. That is no edit of them.
-- Nobody may write this time themselves, so it needs the owner's rights.
create function app.category_changed() returns trigger
  language plpgsql security definer set search_path = ''
  as $$
  declare finished boolean := new.category in ('done', 'cancelled');
  begin
    perform set_config('app.not_an_edit', 'on', true);
    update public.tasks set completed_at = case when finished then now() end
      where project_id = new.project_id and status_id = new.id and (completed_at is not null) <> finished;
    perform set_config('app.not_an_edit', 'off', true);
    return null;
  end $$;
create trigger category_changed after update of category on statuses for each row
  when (new.category <> old.category) execute function app.category_changed();

revoke execute on function app.category_changed() from public;
grant execute on function app.category_changed() to taskpro_app, taskpro_worker;

-- +goose StatementEnd
