-- +goose Up
-- +goose StatementBegin

-- Whoever gets many tasks at once is told once, with their number and without a task.
alter table notifications add column tasks int not null default 1 check (tasks > 0);

-- From now on creators, assignees and commenters watch a task by themselves. This does the same for the tasks that are there.
insert into task_watchers (workspace_id, project_id, task_id, user_id)
  select t.workspace_id, t.project_id, t.id, w.person
  from (select id, created_by as person from tasks
        union select id, assignee_id from tasks where assignee_id is not null
        union select task_id, author_id from comments) w
  join tasks t on t.id = w.id
  join workspace_members m on m.workspace_id = t.workspace_id and m.user_id = w.person
  on conflict do nothing;

-- +goose StatementEnd
