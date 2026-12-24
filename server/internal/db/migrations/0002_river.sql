-- +goose Up
-- +goose StatementBegin

-- The tables of River, the job queue, as its own migrations up to version 8 leave them (riverpgxv5 0.51.2). They are
-- written out so that `migrate` and schema.sql know them. TestTablesOfRiver compares them with the installed River.

create type river.river_job_state as enum ('available', 'cancelled', 'completed', 'discarded', 'pending', 'retryable', 'running', 'scheduled');

create table river.river_job (
  id            bigserial primary key,
  state         river.river_job_state not null default 'available',
  attempt       smallint not null default 0,
  max_attempts  smallint not null default 25,
  attempted_at  timestamptz,
  created_at    timestamptz not null default now(),
  finalized_at  timestamptz,
  scheduled_at  timestamptz not null default now(),
  priority      smallint not null default 1,
  args          jsonb not null,                    -- ids only, never an address, a link or a text
  attempted_by  text[],
  errors        jsonb[],
  kind          text not null,
  metadata      jsonb not null default '{}',
  queue         text not null default 'default',
  tags          varchar(255)[] not null default '{}',
  unique_key    bytea,
  unique_states bit(8),
  constraint finalized_or_finalized_at_null check (
    (finalized_at is null and state not in ('cancelled', 'completed', 'discarded')) or
    (finalized_at is not null and state in ('cancelled', 'completed', 'discarded'))),
  constraint max_attempts_is_positive check (max_attempts > 0),
  constraint priority_in_range check (priority >= 1 and priority <= 4),
  constraint queue_length check (char_length(queue) > 0 and char_length(queue) < 128),
  constraint kind_length check (char_length(kind) > 0 and char_length(kind) < 128)
);

create function river.river_job_state_in_bitmask(bitmask bit(8), state river.river_job_state)
returns boolean
language sql
immutable
as $$
    SELECT CASE state
        WHEN 'available' THEN get_bit(bitmask, 7)
        WHEN 'cancelled' THEN get_bit(bitmask, 6)
        WHEN 'completed' THEN get_bit(bitmask, 5)
        WHEN 'discarded' THEN get_bit(bitmask, 4)
        WHEN 'pending'   THEN get_bit(bitmask, 3)
        WHEN 'retryable' THEN get_bit(bitmask, 2)
        WHEN 'running'   THEN get_bit(bitmask, 1)
        WHEN 'scheduled' THEN get_bit(bitmask, 0)
        ELSE 0
    END = 1;
$$;

create index river_job_kind on river.river_job (kind);
create index river_job_state_and_finalized_at_index on river.river_job (state, finalized_at) where finalized_at is not null;
create index river_job_prioritized_fetching_index on river.river_job (state, queue, priority, scheduled_at, id);
create index river_job_args_index on river.river_job using gin (args);
create index river_job_metadata_index on river.river_job using gin (metadata);
create unique index river_job_unique_idx on river.river_job (unique_key)
  where unique_key is not null and unique_states is not null and river.river_job_state_in_bitmask(unique_states, state);

create unlogged table river.river_leader (
  elected_at timestamptz not null,
  expires_at timestamptz not null,
  leader_id  text not null,
  name       text primary key default 'default',
  constraint name_length check (name = 'default'),
  constraint leader_id_length check (char_length(leader_id) > 0 and char_length(leader_id) < 128)
);

create table river.river_queue (
  name       text primary key not null,
  created_at timestamptz not null default now(),
  metadata   jsonb not null default '{}',
  paused_at  timestamptz,
  updated_at timestamptz not null default current_timestamp
);

create table river.river_notification (            -- River does not use it with PostgreSQL, so nobody has a right to it
  id         bigserial primary key,
  created_at timestamptz not null default now(),
  payload    text not null,
  topic      text not null,
  constraint topic_length check (length(topic) > 0 and length(topic) < 128)
);
create index river_notification_created_at_idx on river.river_notification (created_at);
create index river_notification_topic_id_idx on river.river_notification (topic, id);

-- The first migration gives the roles rights to all tables of River to come. These are the ones that River uses.
alter default privileges in schema river revoke all on tables from taskpro_app, taskpro_auth, taskpro_worker;
alter default privileges in schema river revoke all on sequences from taskpro_app, taskpro_auth, taskpro_worker;
revoke all on all tables in schema river from taskpro_app, taskpro_auth, taskpro_worker;
revoke all on all sequences in schema river from taskpro_app, taskpro_auth, taskpro_worker;
grant usage on sequence river.river_job_id_seq to taskpro_app, taskpro_auth, taskpro_worker;
-- To queue. River reads the whole new row back, and "on conflict" writes the same kind again. So requests can also read
-- the args of other jobs (only ids, and no link works without its signature) and change their kind.
-- The columns are those that River fills. With attempted_at, a job with broken metadata would stop the rescue of all jobs.
grant select, update (kind), insert (id, args, created_at, kind, max_attempts, metadata, priority, queue, scheduled_at, state, tags, unique_key, unique_states)
  on river.river_job to taskpro_app, taskpro_auth;
grant select, insert, update, delete, maintain on river.river_job to taskpro_worker;   -- maintain: River rebuilds the indexes every night
-- If that is cut off, a half-built index named …_ccnew stays: only the owner of the table may remove it. River then
-- skips this index with a warning every night, until somebody drops the half-built one as taskpro_owner.
grant select, insert, update, delete on river.river_leader, river.river_queue to taskpro_worker;

-- +goose StatementEnd
