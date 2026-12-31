-- +goose Up
-- +goose StatementBegin

-- Whoever sees only one of two linked tasks learns nothing of the link, not even that there is one. The event of each task
-- names the other one, so it is read only by those who can read that one too, wherever it has been moved since.
create policy app_links on events as restrictive for select to taskpro_app
  using (kind not in ('task.linked', 'task.unlinked') or exists (select from tasks t where t.id = (data ->> 'other_task_id')::uuid));

-- +goose StatementEnd
