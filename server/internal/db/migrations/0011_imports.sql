-- +goose Up
-- +goose StatementBegin

alter table imports
  add column file_name   text,                     -- as the person called it
  add column content_key text,                     -- of the file in the storage; null for Jira
  add column found       jsonb not null default '{}',   -- what the source contains
  add column result      jsonb not null default '{}',   -- what the last run or trial run did, or would do
  add column problem     text,                     -- why it failed, as a code
  add column is_trial    boolean not null default false,  -- the run of now writes no task
  add column started_by  uuid,                     -- with whose rights it runs
  add column has_secret  boolean not null generated always as (credentials_sealed is not null) stored,  -- because the web server may not read the secret
  add column run         int not null default 0,   -- counts the runs, so that an old one notices that another has begun
  add column stalls      int not null default 0,   -- how often this run was found silent without having done anything since
  add column beat_at     timestamptz;              -- a run that is alive moves it on, see resume_imports; so does a new file or token
create index imports_running on imports (beat_at) where state = 'running';

grant insert (file_name, content_key), update (file_name, content_key, found, result, problem, is_trial, started_by, beat_at, done, failed, total) on imports to taskpro_app;
-- What an import has read, and the token for it, are only for the person who began it.
drop policy app_use on imports;
create policy app_use on imports for all to taskpro_app
  using (workspace_id = (select app.workspace_id()) and created_by = (select app.user_id()) and (select app.can('imports.run')));
drop policy app_read on import_items;
create policy app_read on import_items for select to taskpro_app
  using (exists (select from imports i where i.id = import_id));

grant select (run), update (run, stalls) on imports to taskpro_app;
grant select (has_secret, file_name, content_key, found, result, problem, is_trial, started_by, beat_at) on imports to taskpro_app;

alter table import_items
  add column version int,                          -- of the task when the import wrote it last. Another one now means that somebody has changed it here
  add column stamp   text;                         -- tells whether the source has changed. Null as long as something of the item is missing

-- +goose StatementEnd
