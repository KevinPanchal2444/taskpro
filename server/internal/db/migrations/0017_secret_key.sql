-- +goose Up
-- +goose StatementBegin

-- Secret keys that `taskpro admin rotate-key` has replaced. Only the owner of the tables reads this, when migrate gives the
-- roles their passwords: with an old key in taskpro.env the server would run, but open none of its stored secrets.
create table auth.retired_keys (
  fingerprint bytea primary key check (octet_length(fingerprint) = 32),   -- worked out from the key, leads to nothing
  retired_at  timestamptz not null default now()
);

-- +goose StatementEnd
