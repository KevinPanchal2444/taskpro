-- +goose Up
-- +goose StatementBegin

alter table exports
  add column size_bytes bigint,
  add column problem    text,                      -- why it failed, as a code
  add column tries      int not null default 0,    -- also tells an old try that a new one has begun
  add column beat_at    timestamptz;               -- a try that is alive moves it on
create index exports_running on exports (beat_at) where state = 'running';

-- +goose StatementEnd
