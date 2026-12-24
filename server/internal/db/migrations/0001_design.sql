-- +goose Up
-- +goose StatementBegin

-- The complete database for version 1.0, as one file, so that it can be tested as a whole. PostgreSQL 18 or later.
-- "phase N" after a table says which phase of the work needs it. Until the first release this file may change;
-- phase 1 cuts it into migrations in that order.

-- ───────────────────────────── 1. Roles and schemas ─────────────────────────────
-- The tables belong to the role that runs migrations. The running server never uses that role.
-- Passwords are set by `taskpro migrate`, which derives them from TASKPRO_SECRET_KEY.

do $$ begin create role taskpro_app login; exception when duplicate_object then null; end $$;   -- requests of signed-in people; limited by the access rules below
do $$ begin create role taskpro_auth login; exception when duplicate_object then null; end $$;   -- sign-in, sessions and invitations; the only role that can read passwords
do $$ begin create role taskpro_worker login; exception when duplicate_object then null; end $$;   -- background jobs; sees all workspaces, cannot read passwords

-- A temporary table lives as long as the connection, stands before the real one of the same name, and has no access rules.
do $$ begin execute format('revoke temporary on database %I from public', current_database()); end $$;

create schema auth;    -- people, passwords, sessions. No access rules; protected by grants
create schema app;     -- functions used by the access rules
create schema river;   -- job queue, created and upgraded by River's own migrations

-- ───────────────────────────── 2. People and sessions ─────────────────────────────

create table auth.users (                                             -- phase 1
  id                uuid primary key default uuidv7(),
  email             text not null check (email = lower(email) and length(email) between 3 and 254),
  name              text not null check (length(name) between 1 and 100),
  password_hash     text,                          -- Argon2id; null if the person only uses single sign-on
  locale            text not null default 'en',
  timezone          text not null default 'UTC',
  avatar_key        text,
  is_instance_admin boolean not null default false,
  created_at        timestamptz not null default now(),
  updated_at        timestamptz not null default now(),
  deactivated_at    timestamptz,
  deleted_at        timestamptz,                   -- name and email are already blanked when this is set
  unique (email)
);

create table auth.instance_settings (                                 -- phase 1
  only_row               boolean primary key default true check (only_row),
  name                   text not null default 'Taskpro',
  setup_completed_at     timestamptz,
  feed_epoch             uuid not null default uuidv7(),   -- replaced by every restore
  min_password_length    int not null default 15 check (min_password_length between 8 and 64),
  password_sign_in       boolean not null default true,
  totp_required          boolean not null default false,
  who_creates_workspaces text not null default 'admins' check (who_creates_workspaces in ('admins', 'everyone')),
  push_enabled           boolean not null default false,
  security_log_days      int not null default 365 check (security_log_days between 30 and 3650),
  update_check           boolean not null default false,   -- phase 7: ask the project site for newer versions
  maintenance_since      timestamptz,              -- set while an update or restore runs; servers then answer 503
  last_backup_at         timestamptz,              -- written by `taskpro backup`, shown to the administrator
  last_backup_bytes      bigint,
  last_trial_at          timestamptz,              -- when a backup was last loaded into an empty database and found complete
  updated_at             timestamptz not null default now()
);

create table auth.sessions (                                          -- phase 1
  id               uuid primary key default uuidv7(),
  user_id          uuid not null references auth.users (id) on delete cascade,
  kind             text not null check (kind in ('web', 'app')),
  token_hash       bytea not null,                 -- SHA-256 of the cookie or access token
  token_expires_at timestamptz not null,           -- moves forward while the session is used
  expires_at       timestamptz not null,           -- never moves
  needs_totp       boolean not null default false, -- true between password and code
  through_sso      boolean not null default false, -- phase 4: such an app session ends after 30 days instead of 180
  confirmed_at     timestamptz not null default now(),
  created_at       timestamptz not null default now(),
  last_seen_at     timestamptz not null default now(),
  ip               inet,
  user_agent       text,
  device_name      text,
  ended_at         timestamptz,
  unique (token_hash)
);
create index sessions_user on auth.sessions (user_id) where ended_at is null;

create table auth.email_tokens (                                      -- phase 1
  id         uuid primary key default uuidv7(),    -- the mailed link is this id plus a signature, so no secret is stored
  user_id    uuid not null references auth.users (id) on delete cascade,
  purpose    text not null check (purpose in ('reset_password', 'change_email', 'stop_email_change')),
  new_email  text,
  created_at timestamptz not null default now(),
  expires_at timestamptz not null,
  used_at    timestamptz
);

create unlogged table auth.throttles (                                -- phase 1
  key           text primary key,                  -- for example 'sign-in:' plus a hash of the address
  hits          int not null default 1,
  window_start  timestamptz not null default now(),
  blocked_until timestamptz
);

create table auth.security_events (                                   -- phase 1
  id         uuid primary key default uuidv7(),
  created_at timestamptz not null default now(),
  kind       text not null,                        -- 'sign_in', 'sign_in_failed', 'password_changed' …
  user_id    uuid references auth.users (id) on delete set null,
  actor_id   uuid references auth.users (id) on delete set null,
  ip         inet,
  user_agent text,
  data       jsonb not null default '{}'
);
create index security_events_user on auth.security_events (user_id, id desc);

-- ───────────────────────────── 3. Workspaces ─────────────────────────────

create table workspaces (                                             -- phase 1
  id                      uuid primary key default uuidv7(),
  name                    text not null check (length(name) between 1 and 80),
  slug                    text not null check (slug ~ '^[a-z0-9](-?[a-z0-9])*$' and length(slug) between 2 and 40),
  members_create_projects boolean not null default true,
  members_create_tokens   boolean not null default true,
  created_at              timestamptz not null default now(),
  updated_at              timestamptz not null default now(),
  deleted_at              timestamptz,
  unique (slug)
);

create table workspace_counters (                                     -- phase 1
  workspace_id uuid primary key references workspaces (id) on delete cascade,
  last_seq     bigint not null default 0           -- number of the newest event; locked until the change commits
) with (fillfactor = 50);

-- Roles an organisation makes for itself. The eight fixed roles are not rows here; what they may do is in app.fixed_role().
-- The last two workspace permissions, owners.manage and workspace.delete, cannot be put into an own role.
create table roles (                                                  -- phase 4
  id           uuid primary key default uuidv7(),
  workspace_id uuid not null references workspaces (id) on delete cascade,
  scope        text not null check (scope in ('workspace', 'project')),
  name         text not null check (length(name) between 1 and 40),
  permissions  text[] not null,
  created_at   timestamptz not null default now(),
  updated_at   timestamptz not null default now(),
  unique (workspace_id, id),
  check (case scope
    when 'workspace' then 'workspace.read' = any (permissions)
      and ('members.read' = any (permissions) or not permissions && array['members.manage', 'invitations.manage', 'roles.manage'])
      and permissions <@
      array['workspace.read', 'members.read', 'views.own', 'labels.create', 'projects.create',
      'labels.manage', 'types.manage', 'fields.manage', 'invitations.manage', 'members.manage',
      'roles.manage', 'projects.manage_open', 'projects.join', 'imports.run', 'workspace.export',
      'webhooks.manage', 'audit.read', 'workspace.manage']
    else 'project.read' = any (permissions) and permissions <@
      array['project.read', 'comments.write', 'files.write', 'tasks.create', 'tasks.edit',
      'tasks.delete', 'comments.moderate', 'tasks.purge', 'project.export', 'project.members',
      'project.manage', 'project.delete']
      and ('tasks.edit' = any (permissions) or not permissions && array['tasks.delete', 'tasks.purge', 'project.manage'])
    end)
);
create unique index roles_name on roles (workspace_id, scope, lower(name));

create table workspace_members (                                      -- phase 1
  workspace_id uuid not null references workspaces (id) on delete cascade,
  user_id      uuid not null references auth.users (id),
  role         text not null check (role in ('owner', 'admin', 'member', 'guest')),
  role_id      uuid,                               -- phase 4: an own role; its permissions replace those of a member
  joined_at    timestamptz not null default now(),
  removed_at   timestamptz,                        -- rows stay, so old tasks keep their author
  primary key (workspace_id, user_id),
  check (role_id is null or role = 'member'),
  foreign key (workspace_id, role_id) references roles (workspace_id, id)
);
create index workspace_members_user on workspace_members (user_id) where removed_at is null;

create table invitations (                                            -- phase 1
  id           uuid primary key default uuidv7(),  -- the mailed link is this id plus a signature
  workspace_id uuid not null references workspaces (id) on delete cascade,
  email        text not null check (email = lower(email)),
  role         text not null check (role in ('admin', 'member', 'guest')),   -- an owner is made afterwards
  project_id   uuid,                               -- phase 2: also adds the person to this project
  project_role text check (project_role in ('manager', 'contributor', 'commenter', 'viewer')),
  invited_by   uuid not null references auth.users (id),
  created_at   timestamptz not null default now(),
  last_sent_at timestamptz,
  expires_at   timestamptz not null,
  accepted_at  timestamptz,
  accepted_by  uuid references auth.users (id),
  cancelled_at timestamptz,
  check ((project_id is null) = (project_role is null)),
  check (role <> 'guest' or project_id is not null)
);
create unique index invitations_open on invitations (workspace_id, email) where accepted_at is null and cancelled_at is null;

-- ───────────────────────────── 4. Projects ─────────────────────────────

create table projects (                                               -- phase 2
  id           uuid primary key default uuidv7(),
  workspace_id uuid not null references workspaces (id) on delete cascade,
  key          text not null check (key ~ '^[A-Z][A-Z0-9]{1,9}$'),
  name         text not null check (length(name) between 1 and 120),
  description  text not null default '' check (length(description) <= 20000),
  visibility   text not null default 'workspace' check (visibility in ('workspace', 'private')),
  default_role text not null default 'contributor' check (default_role in ('contributor', 'commenter', 'viewer')),
  next_number  int not null default 1 check (next_number > 0),
  created_by   uuid not null,
  created_at   timestamptz not null default now(),
  updated_at   timestamptz not null default now(),
  archived_at  timestamptz,
  deleted_at   timestamptz,
  unique (workspace_id, key),
  unique (workspace_id, id),
  foreign key (workspace_id, created_by) references workspace_members (workspace_id, user_id)
);

alter table invitations add foreign key (workspace_id, project_id) references projects (workspace_id, id) on delete cascade;

create table project_members (                                        -- phase 2
  workspace_id uuid not null,
  project_id   uuid not null,
  user_id      uuid not null,
  role         text not null check (role in ('manager', 'contributor', 'commenter', 'viewer')),
  role_id      uuid,                               -- phase 4: an own role; its permissions replace those of a viewer
  created_at   timestamptz not null default now(),
  primary key (project_id, user_id),
  check (role_id is null or role = 'viewer'),
  foreign key (workspace_id, role_id) references roles (workspace_id, id),
  foreign key (workspace_id, project_id) references projects (workspace_id, id) on delete cascade,
  foreign key (workspace_id, user_id) references workspace_members (workspace_id, user_id)
);
create index project_members_user on project_members (workspace_id, user_id);

create table statuses (                                               -- phase 2
  id           uuid primary key default uuidv7(),
  workspace_id uuid not null,
  project_id   uuid not null,
  name         text not null check (length(name) between 1 and 40),
  category     text not null check (category in ('backlog', 'todo', 'in_progress', 'done', 'cancelled')),
  color        text not null check (color in ('gray', 'blue', 'cyan', 'green', 'amber', 'red', 'pink', 'violet')),
  position     int not null,
  created_at   timestamptz not null default now(),
  unique (project_id, id),
  foreign key (workspace_id, project_id) references projects (workspace_id, id) on delete cascade
);
create unique index statuses_name on statuses (project_id, lower(name));

-- ───────────────────────────── 5. Tasks ─────────────────────────────

create table task_types (                                             -- phase 2
  id           uuid primary key default uuidv7(),
  workspace_id uuid not null references workspaces (id) on delete cascade,
  name         text not null check (length(name) between 1 and 40),
  icon         text not null,
  color        text not null check (color in ('gray', 'blue', 'cyan', 'green', 'amber', 'red', 'pink', 'violet')),
  position     int not null,
  is_default   boolean not null default false,
  archived_at  timestamptz,
  unique (workspace_id, id)
);
create unique index task_types_name on task_types (workspace_id, lower(name)) where archived_at is null;
create unique index task_types_default on task_types (workspace_id) where is_default;

create table tasks (                                                  -- phase 2
  id              uuid primary key default uuidv7(),
  workspace_id    uuid not null,
  project_id      uuid not null,
  number          int not null check (number > 0),
  type_id         uuid not null,
  status_id       uuid not null,
  parent_id       uuid,
  title           text not null check (length(title) between 1 and 500),
  description     text not null default '' check (length(description) <= 100000),   -- Markdown
  priority        smallint not null default 0 check (priority between 0 and 4),     -- none, low, medium, high, urgent
  assignee_id     uuid,
  start_date      date,
  due_date        date,
  rank            text collate "C" not null,       -- place in the project's manual order
  custom          jsonb not null default '{}' check (jsonb_typeof(custom) = 'object'),   -- phase 3
  version         int not null default 1,
  external_author text,                            -- phase 3: name from the old system when that person has no account
  created_by      uuid not null,
  created_at      timestamptz not null default now(),
  updated_at      timestamptz not null default now(),
  completed_at    timestamptz,
  deleted_at      timestamptz,                     -- in the bin
  deleted_by      uuid,
  search          tsvector generated always as (
                    setweight(to_tsvector('simple'::regconfig, title), 'A') ||
                    setweight(to_tsvector('simple'::regconfig, description), 'C')) stored,   -- phase 3
  unique (project_id, number),
  unique (project_id, id),
  check (start_date is null or due_date is null or start_date <= due_date),
  check (parent_id is distinct from id),
  foreign key (workspace_id, project_id) references projects (workspace_id, id) on delete cascade,
  foreign key (workspace_id, type_id) references task_types (workspace_id, id),
  foreign key (project_id, status_id) references statuses (project_id, id),
  foreign key (project_id, parent_id) references tasks (project_id, id) deferrable initially deferred,
  foreign key (workspace_id, assignee_id) references workspace_members (workspace_id, user_id),
  foreign key (workspace_id, created_by) references workspace_members (workspace_id, user_id)
);
create index tasks_board    on tasks (project_id, status_id, rank, id) where deleted_at is null;
create index tasks_order    on tasks (project_id, rank, id) where deleted_at is null;
create index tasks_updated  on tasks (project_id, updated_at desc, id);
create index tasks_recent   on tasks (workspace_id, updated_at desc, id) where deleted_at is null;
create index tasks_due      on tasks (project_id, due_date, id) where deleted_at is null and completed_at is null;
create index tasks_mine     on tasks (workspace_id, assignee_id, due_date, id) where deleted_at is null and completed_at is null;
create index tasks_people   on tasks (project_id, created_by, assignee_id);            -- for the list of people a guest may know
create index tasks_parent   on tasks (project_id, parent_id) where parent_id is not null;
create index tasks_bin      on tasks (deleted_at) where deleted_at is not null;
create index tasks_search   on tasks using gin (search);

create table task_aliases (                                           -- phase 3
  workspace_id uuid not null,
  alias        text not null check (alias = upper(alias)),            -- an old key such as OPS-12
  project_id   uuid not null,
  task_id      uuid not null,
  primary key (workspace_id, alias),
  foreign key (workspace_id, project_id) references projects (workspace_id, id) on delete cascade,
  foreign key (project_id, task_id) references tasks (project_id, id) on update cascade on delete cascade
);
create index task_aliases_task on task_aliases (task_id);

create table labels (                                                 -- phase 2
  id           uuid primary key default uuidv7(),
  workspace_id uuid not null references workspaces (id) on delete cascade,
  name         text not null check (length(name) between 1 and 40),
  color        text not null check (color in ('gray', 'blue', 'cyan', 'green', 'amber', 'red', 'pink', 'violet')),
  created_at   timestamptz not null default now(),
  unique (workspace_id, id)
);
create unique index labels_name on labels (workspace_id, lower(name));

create table task_labels (                                            -- phase 2
  workspace_id uuid not null,
  project_id   uuid not null,
  task_id      uuid not null,
  label_id     uuid not null,
  primary key (task_id, label_id),
  foreign key (workspace_id, project_id) references projects (workspace_id, id) on delete cascade,
  foreign key (project_id, task_id) references tasks (project_id, id) on update cascade on delete cascade,
  foreign key (workspace_id, label_id) references labels (workspace_id, id) on delete cascade
);
create index task_labels_label on task_labels (label_id, task_id);

create table task_watchers (                                          -- phase 3
  workspace_id uuid not null,
  project_id   uuid not null,
  task_id      uuid not null,
  user_id      uuid not null,
  stopped      boolean not null default false,     -- the person switched it off; nothing switches it on again but themselves
  primary key (task_id, user_id),
  foreign key (workspace_id, project_id) references projects (workspace_id, id) on delete cascade,
  foreign key (project_id, task_id) references tasks (project_id, id) on update cascade on delete cascade,
  foreign key (workspace_id, user_id) references workspace_members (workspace_id, user_id)
);

create table comments (                                               -- phase 2
  id              uuid primary key default uuidv7(),
  workspace_id    uuid not null,
  project_id      uuid not null,
  task_id         uuid not null,
  author_id       uuid not null,
  external_author text,                            -- phase 3
  body            text not null check (length(body) between 1 and 50000),           -- Markdown
  created_at      timestamptz not null default now(),
  edited_at       timestamptz,
  search          tsvector generated always as (to_tsvector('simple'::regconfig, body)) stored,   -- phase 3
  unique (task_id, id),
  foreign key (workspace_id, project_id) references projects (workspace_id, id) on delete cascade,
  foreign key (project_id, task_id) references tasks (project_id, id) on update cascade on delete cascade,
  foreign key (workspace_id, author_id) references workspace_members (workspace_id, user_id)
);
create index comments_people on comments (project_id, author_id);
create index comments_search on comments using gin (search);

create table task_links (                                             -- phase 3
  id              uuid primary key default uuidv7(),
  workspace_id    uuid not null,
  from_project_id uuid not null,
  from_task_id    uuid not null,
  to_project_id   uuid not null,
  to_task_id      uuid not null,
  kind            text not null check (kind in ('blocks', 'relates', 'duplicates')),
  created_by      uuid not null,
  created_at      timestamptz not null default now(),
  check (from_task_id <> to_task_id),
  foreign key (workspace_id, from_project_id) references projects (workspace_id, id) on delete cascade,
  foreign key (workspace_id, to_project_id) references projects (workspace_id, id) on delete cascade,
  foreign key (from_project_id, from_task_id) references tasks (project_id, id) on update cascade on delete cascade,
  foreign key (to_project_id, to_task_id) references tasks (project_id, id) on update cascade on delete cascade,
  foreign key (workspace_id, created_by) references workspace_members (workspace_id, user_id)
);
create index task_links_from on task_links (from_task_id);
create index task_links_to   on task_links (to_task_id);
create unique index task_links_once on task_links (least(from_task_id, to_task_id), greatest(from_task_id, to_task_id), kind);   -- in either direction

create table files (                                                  -- phase 3
  id            uuid primary key default uuidv7(),
  workspace_id  uuid not null references workspaces (id) on delete cascade,
  project_id    uuid,                              -- null until the file is attached to a task
  task_id       uuid,
  comment_id    uuid,
  uploaded_by   uuid not null,
  name          text not null check (length(name) between 1 and 255),
  content_type  text not null,                     -- decided by the server from the content
  size_bytes    bigint not null check (size_bytes >= 0),
  sha256        bytea not null check (octet_length(sha256) = 32),
  storage_key   text not null,
  width         int,
  height        int,
  has_thumbnail boolean not null default false,
  created_at    timestamptz not null default now(),
  deleted_at    timestamptz,
  unique (storage_key),
  check ((project_id is null) = (task_id is null)),
  check (comment_id is null or task_id is not null),
  foreign key (workspace_id, project_id) references projects (workspace_id, id) on delete cascade,
  foreign key (project_id, task_id) references tasks (project_id, id) on update cascade on delete cascade,
  foreign key (task_id, comment_id) references comments (task_id, id) on delete set null (comment_id),
  foreign key (workspace_id, uploaded_by) references workspace_members (workspace_id, user_id)
);
create index files_task    on files (task_id) where task_id is not null;
create index files_comment on files (comment_id) where comment_id is not null;
create index files_loose   on files (created_at) where task_id is null;
create index files_deleted on files (deleted_at) where deleted_at is not null;

create table custom_fields (                                          -- phase 3
  id           uuid primary key default uuidv7(),
  workspace_id uuid not null references workspaces (id) on delete cascade,
  name         text not null check (length(name) between 1 and 60),
  kind         text not null check (kind in ('text', 'number', 'date', 'select', 'multi_select', 'checkbox', 'url', 'person')),
  options      jsonb not null default '[]' check (jsonb_typeof(options) = 'array'),
  created_at   timestamptz not null default now(),
  archived_at  timestamptz,
  unique (workspace_id, id)
);
create unique index custom_fields_name on custom_fields (workspace_id, lower(name)) where archived_at is null;

create table project_fields (                                         -- phase 3
  workspace_id uuid not null,
  project_id   uuid not null,
  field_id     uuid not null,
  position     int not null,
  required     boolean not null default false,
  primary key (project_id, field_id),
  foreign key (workspace_id, project_id) references projects (workspace_id, id) on delete cascade,
  foreign key (workspace_id, field_id) references custom_fields (workspace_id, id) on delete cascade
);

create table views (                                                  -- phase 3
  id           uuid primary key default uuidv7(),
  workspace_id uuid not null references workspaces (id) on delete cascade,
  project_id   uuid,                               -- null for a view across projects
  owner_id     uuid not null,
  name         text not null check (length(name) between 1 and 80),
  layout       text not null check (layout in ('list', 'board', 'calendar')),
  query        jsonb not null check (jsonb_typeof(query) = 'object'),
  shared       boolean not null default false,
  created_at   timestamptz not null default now(),
  updated_at   timestamptz not null default now(),
  foreign key (workspace_id, project_id) references projects (workspace_id, id) on delete cascade,
  foreign key (workspace_id, owner_id) references workspace_members (workspace_id, user_id)
);
create index views_workspace on views (workspace_id, project_id);

-- ───────────────────────────── 6. Events and notifications ─────────────────────────────

create table events (                                                 -- phase 1
  workspace_id    uuid not null references workspaces (id) on delete cascade,
  seq             bigint not null,                 -- from workspace_counters; order equals commit order
  created_at      timestamptz not null default now(),
  kind            text not null,                   -- 'task.updated', 'member.removed' …
  audience        text not null check (audience in ('project', 'workspace', 'members', 'person', 'admins')),
  is_audit        boolean not null default false,  -- also shown in the audit log
  project_id      uuid,                            -- no foreign keys here: history outlives what it describes
  task_id         uuid,
  person_id       uuid,                            -- whom it concerns; the only reader if audience is 'person'
  actor_id        uuid,                            -- null for the system
  via             text not null check (via in ('web', 'app', 'token', 'import', 'system')),
  subject_id      uuid,
  subject_version int,
  data            jsonb not null default '{}',
  request_id      uuid,
  ip              inet,                            -- audit events only
  primary key (workspace_id, seq),
  check (audience <> 'project' or project_id is not null),
  check (audience <> 'person' or person_id is not null),
  check (audience <> 'admins' or is_audit)
);
create index events_task    on events (task_id, seq) where task_id is not null;
create index events_project on events (project_id, seq) where project_id is not null;
create index events_audit   on events (workspace_id, seq desc) where is_audit;

create table notifications (                                          -- phase 3
  id           uuid primary key default uuidv7(),
  workspace_id uuid not null,
  user_id      uuid not null,
  kind         text not null check (kind in ('assigned', 'mentioned', 'commented', 'status_changed', 'due_soon', 'overdue', 'added_to_project')),
  project_id   uuid,
  task_id      uuid,
  actor_id     uuid,
  event_seq    bigint,
  dedupe_key   text not null,                      -- makes a repeated job harmless
  created_at   timestamptz not null default now(),
  read_at      timestamptz,
  emailed_at   timestamptz,                        -- set when mailed, or when the person does not want mail
  pushed_at    timestamptz,                        -- phase 5
  unique (user_id, dedupe_key),
  foreign key (workspace_id, user_id) references workspace_members (workspace_id, user_id),
  foreign key (workspace_id, project_id) references projects (workspace_id, id) on delete cascade,
  foreign key (project_id, task_id) references tasks (project_id, id) on update cascade on delete cascade
);
create index notifications_inbox  on notifications (workspace_id, user_id, id desc);
create index notifications_unread on notifications (workspace_id, user_id) where read_at is null;
create index notifications_mail   on notifications (created_at) where read_at is null and emailed_at is null;
create index notifications_task   on notifications (task_id) where task_id is not null;

create table notification_settings (                                  -- phase 3
  workspace_id uuid not null,
  user_id      uuid not null,
  settings     jsonb not null check (jsonb_typeof(settings) = 'object'),
  updated_at   timestamptz not null default now(),
  primary key (workspace_id, user_id),
  foreign key (workspace_id, user_id) references workspace_members (workspace_id, user_id)
);

-- ───────────────────────────── 7. Integrations, import and export ─────────────────────────────

create table idempotency_keys (                                       -- phase 2
  user_id         uuid not null references auth.users (id) on delete cascade,
  key             text not null check (length(key) between 8 and 100),
  request_hash    bytea not null,
  response_status int,
  response_body   jsonb,
  created_at      timestamptz not null default now(),
  primary key (user_id, key)
);
create index idempotency_keys_old on idempotency_keys (created_at);

create table imports (                                                -- phase 3
  id                 uuid primary key default uuidv7(),
  workspace_id       uuid not null references workspaces (id) on delete cascade,
  source             text not null check (source in ('csv', 'jira', 'taskpro')),   -- taskpro: an export of this product
  state              text not null default 'draft' check (state in ('draft', 'ready', 'running', 'finished', 'failed', 'cancelled')),
  options            jsonb not null default '{}',
  mapping            jsonb not null default '{}',
  credentials_sealed bytea,                        -- encrypted; removed when the import ends
  total              int,
  done               int not null default 0,
  failed             int not null default 0,
  created_by         uuid not null,
  created_at         timestamptz not null default now(),
  finished_at        timestamptz,
  unique (workspace_id, id),
  foreign key (workspace_id, created_by) references workspace_members (workspace_id, user_id)
);

create table import_items (                                           -- phase 3
  import_id    uuid not null,
  workspace_id uuid not null references workspaces (id) on delete cascade,
  kind         text not null check (kind in ('project', 'task', 'comment', 'file', 'link')),
  source_id    text not null,
  target_id    uuid,
  problem      text,
  primary key (import_id, kind, source_id),
  foreign key (workspace_id, import_id) references imports (workspace_id, id) on delete cascade
);

create table exports (                                                -- phase 3
  id           uuid primary key default uuidv7(),
  workspace_id uuid references workspaces (id) on delete cascade,      -- null for a person's own data
  user_id      uuid not null references auth.users (id) on delete cascade,
  kind         text not null check (kind in ('project', 'workspace', 'audit', 'personal')),
  project_id   uuid,
  state        text not null default 'waiting' check (state in ('waiting', 'running', 'finished', 'failed')),
  storage_key  text,
  created_at   timestamptz not null default now(),
  expires_at   timestamptz not null default now() + interval '7 days'
);

create table webhooks (                                               -- phase 4
  id            uuid primary key default uuidv7(),
  workspace_id  uuid not null references workspaces (id) on delete cascade,
  project_id    uuid,                              -- null: every project the whole workspace can see
  url           text not null check (url ~ '^https?://' and length(url) <= 2000),
  secret_sealed bytea not null,
  old_secret_sealed bytea,                         -- still used for a day after a new secret was made
  old_secret_until  timestamptz,
  event_kinds   text[] not null check (cardinality(event_kinds) > 0),
  enabled       boolean not null default true,
  failing_since timestamptz,
  created_by    uuid not null,
  created_at    timestamptz not null default now(),
  updated_at    timestamptz not null default now(),
  unique (workspace_id, id),
  foreign key (workspace_id, project_id) references projects (workspace_id, id) on delete cascade,
  foreign key (workspace_id, created_by) references workspace_members (workspace_id, user_id)
);

create table webhook_deliveries (                                     -- phase 4
  id              uuid primary key default uuidv7(),
  workspace_id    uuid not null references workspaces (id) on delete cascade,
  webhook_id      uuid not null,
  event_seq       bigint not null,
  state           text not null check (state in ('waiting', 'sent', 'failed')),
  attempts        int not null default 0,
  response_status int,
  problem         text,
  created_at      timestamptz not null default now(),
  finished_at     timestamptz,
  unique (webhook_id, event_seq),
  foreign key (workspace_id, webhook_id) references webhooks (workspace_id, id) on delete cascade
);

-- ───────────────────────────── 8. More ways to sign in ─────────────────────────────

create table auth.totp (                                              -- phase 4
  user_id       uuid primary key references auth.users (id) on delete cascade,
  secret_sealed bytea not null,
  activated_at  timestamptz,
  last_counter  bigint not null default 0          -- a code cannot be used twice
);

create table auth.recovery_codes (                                    -- phase 4
  user_id   uuid not null references auth.users (id) on delete cascade,
  code_hash bytea not null,
  used_at   timestamptz,
  primary key (user_id, code_hash)
);

create table auth.identity_providers (                                -- phase 4
  id                   uuid primary key default uuidv7(),
  name                 text not null check (length(name) between 1 and 60),
  issuer               text not null check (issuer ~ '^https://'),
  client_id            text not null,
  client_secret_sealed bytea not null,
  email_domains        text[] not null default '{}',   -- the provider is trusted for these addresses
  vouches_for_addresses boolean not null default false, -- the administrator says: only we give out addresses there
  creates_accounts     boolean not null default false,
  default_workspace_id uuid references workspaces (id) on delete set null,
  enabled              boolean not null default false,
  created_at           timestamptz not null default now(),
  updated_at           timestamptz not null default now()
);

create table auth.user_identities (                                   -- phase 4
  provider_id  uuid not null references auth.identity_providers (id) on delete cascade,
  subject      text not null,
  user_id      uuid not null references auth.users (id) on delete cascade,
  created_at   timestamptz not null default now(),
  last_used_at timestamptz,
  primary key (provider_id, subject)
);
create index user_identities_user on auth.user_identities (user_id);

create table auth.api_tokens (                                        -- phase 4
  id           uuid primary key default uuidv7(),
  user_id      uuid not null references auth.users (id) on delete cascade,
  workspace_id uuid not null references workspaces (id) on delete cascade,
  name         text not null check (length(name) between 1 and 80),
  token_hash   bytea not null,
  scopes       text[] not null check (cardinality(scopes) > 0 and scopes <@ array['read', 'write', 'manage']),
  created_at   timestamptz not null default now(),
  expires_at   timestamptz not null,
  last_used_at timestamptz,
  revoked_at   timestamptz,
  unique (token_hash)
);
create index api_tokens_user on auth.api_tokens (user_id);

create table auth.auth_codes (                                        -- phase 5
  code_hash      bytea primary key,
  user_id        uuid not null references auth.users (id) on delete cascade,
  client_id      text not null,
  redirect_uri   text not null,
  code_challenge text not null,
  device_name    text,
  through_sso    boolean not null,                 -- how the browser was signed in
  expires_at     timestamptz not null,
  used_at        timestamptz
);

create table auth.refresh_tokens (                                    -- phase 5
  token_hash bytea primary key,                    -- the next token is worked out from the old one, never stored
  session_id uuid not null references auth.sessions (id) on delete cascade,
  created_at timestamptz not null default now(),
  expires_at timestamptz not null,
  used_at    timestamptz                           -- a second use ends the session
);
create index refresh_tokens_session on auth.refresh_tokens (session_id);

create table auth.devices (                                           -- phase 5
  id            uuid primary key default uuidv7(),
  user_id       uuid not null references auth.users (id) on delete cascade,
  session_id    uuid not null references auth.sessions (id) on delete cascade,
  platform      text not null check (platform in ('ios', 'android')),
  push_handle   text not null,                     -- issued by the push relay; useless to any other server
  read_key_hash bytea not null,                    -- lets the phone fetch one notification at a time
  created_at    timestamptz not null default now(),
  failed_at     timestamptz,
  unique (push_handle),
  unique (read_key_hash)
);
create index devices_user on auth.devices (user_id);

-- ───────────────────────────── 9. Functions used by the access rules ─────────────────────────────
-- The server sets app.user_id and app.workspace_id at the start of every transaction, for that transaction only.
-- "security definer" functions run as the owner, who is not limited by the rules. Each one checks for itself.

create function app.user_id() returns uuid
  language sql stable set search_path = ''
  as $$ select nullif(current_setting('app.user_id', true), '')::uuid $$;

-- The chosen workspace, but only if the person is still a member of it.
create function app.workspace_id() returns uuid
  language sql stable security definer set search_path = ''
  as $$
    select m.workspace_id
    from public.workspace_members m
    join public.workspaces w on w.id = m.workspace_id and w.deleted_at is null
    where m.workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid
      and m.user_id = (select app.user_id())
      and m.removed_at is null
  $$;

-- What the eight fixed roles may do. The same lists stand in access/permissions.json; a test compares them.
create function app.fixed_role(role text) returns text[]
  language sql immutable set search_path = ''
  as $$ select case role
    when 'owner'       then array['workspace.read', 'members.read', 'views.own', 'labels.create', 'projects.create',
                        'labels.manage', 'types.manage', 'fields.manage', 'invitations.manage', 'members.manage',
                        'roles.manage', 'projects.manage_open', 'projects.join', 'imports.run', 'workspace.export',
                        'webhooks.manage', 'audit.read', 'workspace.manage', 'owners.manage', 'workspace.delete']
    when 'admin'       then array['workspace.read', 'members.read', 'views.own', 'labels.create', 'projects.create',
                        'labels.manage', 'types.manage', 'fields.manage', 'invitations.manage', 'members.manage',
                        'roles.manage', 'projects.manage_open', 'projects.join', 'imports.run', 'workspace.export',
                        'webhooks.manage', 'audit.read', 'workspace.manage']
    when 'member'      then array['workspace.read', 'members.read', 'views.own', 'labels.create']
    when 'guest'       then array['workspace.read', 'views.own']
    when 'manager'     then array['project.read', 'comments.write', 'files.write', 'tasks.create', 'tasks.edit',
                        'tasks.delete', 'comments.moderate', 'tasks.purge', 'project.export', 'project.members',
                        'project.manage', 'project.delete']
    when 'contributor' then array['project.read', 'comments.write', 'files.write', 'tasks.create', 'tasks.edit', 'tasks.delete']
    when 'commenter'   then array['project.read', 'comments.write', 'files.write']
    when 'viewer'      then array['project.read']
    else '{}' end $$;

create function app.is_full_member() returns boolean
  language sql stable security definer set search_path = ''
  as $$
    select exists (select 1 from public.workspace_members m
                   where m.workspace_id = (select app.workspace_id()) and m.user_id = (select app.user_id())
                     and m.removed_at is null and m.role <> 'guest')
  $$;

-- What the person may do in the chosen workspace, apart from projects.
create function app.my_permissions() returns text[]
  language sql stable security definer set search_path = ''
  as $$
    select coalesce((
      select case when m.role_id is not null then r.permissions
                  when m.role = 'member' and w.members_create_projects then app.fixed_role('member') || array['projects.create']
                  else app.fixed_role(m.role) end
      from public.workspace_members m
      join public.workspaces w on w.id = m.workspace_id
      left join public.roles r on r.workspace_id = m.workspace_id and r.id = m.role_id and r.scope = 'workspace'
      where m.workspace_id = (select app.workspace_id()) and m.user_id = (select app.user_id()) and m.removed_at is null
    ), '{}')
  $$;

create function app.can(permission text) returns boolean
  language sql stable set search_path = ''
  as $$ select permission = any (app.my_permissions()) $$;

create function app.my_workspaces() returns uuid[]
  language sql stable security definer set search_path = ''
  as $$
    select coalesce(array_agg(m.workspace_id), '{}')
    from public.workspace_members m
    join public.workspaces w on w.id = m.workspace_id and w.deleted_at is null
    where m.user_id = (select app.user_id()) and m.removed_at is null
  $$;

-- The one definition of who may do what in which project. A person gets the permissions of their own role in the
-- project and those that an open project gives to everybody, together.
create function app.project_access() returns table (project_id uuid, permissions text[], archived boolean, deleted boolean)
  language sql stable security definer set search_path = ''
  as $$
    select p.id,
           case when pm.user_id is null then '{}'::text[]
                when pm.role_id is not null then coalesce(r.permissions, '{}')
                else app.fixed_role(pm.role) end
           || case when p.visibility <> 'workspace' or m.role = 'guest' then '{}'::text[]
                   when (select app.can('projects.manage_open')) then app.fixed_role('manager')
                   else app.fixed_role(p.default_role) end,
           p.archived_at is not null, p.deleted_at is not null
    from public.projects p
    join public.workspace_members m
      on m.workspace_id = p.workspace_id and m.user_id = (select app.user_id()) and m.removed_at is null
    left join public.project_members pm on pm.project_id = p.id and pm.user_id = m.user_id
    left join public.roles r on r.workspace_id = pm.workspace_id and r.id = pm.role_id and r.scope = 'project'
    where p.workspace_id = (select app.workspace_id())
  $$;

-- Projects in which the person has this permission. Archived projects count only when asked for,
-- which makes them read-only.
create function app.projects_with(permission text, include_archived boolean default false) returns uuid[]
  language sql stable security definer set search_path = ''
  as $$
    select coalesce(array_agg(a.project_id), '{}') from app.project_access() a
    where permission = any (a.permissions) and not a.deleted and (include_archived or not a.archived)
  $$;

-- Deleted projects the person may restore within 30 days.
create function app.deleted_projects() returns uuid[]
  language sql stable security definer set search_path = ''
  as $$ select coalesce(array_agg(a.project_id), '{}') from app.project_access() a where a.deleted and 'project.delete' = any (a.permissions) $$;

-- Nobody gives away more than they have, and nobody changes a person who has more than they do.
-- The two lowest roles are open to everybody who manages people.
create function app.may_give(role text, role_id uuid) returns boolean
  language sql stable security definer set search_path = ''
  as $$
    select case when role_id is null and role in ('member', 'guest') then true
                when role_id is null then app.fixed_role(role) <@ app.my_permissions()
                else exists (select 1 from public.roles r
                             where r.id = may_give.role_id and r.workspace_id = (select app.workspace_id())
                               and r.scope = 'workspace' and r.permissions <@ app.my_permissions()) end
  $$;

create function app.may_give_in(project uuid, role text, role_id uuid) returns boolean
  language sql stable security definer set search_path = ''
  as $$
    select exists (
      select 1 from app.project_access() a
      where a.project_id = project and 'project.members' = any (a.permissions) and not a.archived and not a.deleted
        and case when role_id is null then app.fixed_role(role) <@ a.permissions
                 else exists (select 1 from public.roles r
                              where r.id = may_give_in.role_id and r.workspace_id = (select app.workspace_id())
                                and r.scope = 'project' and r.permissions <@ a.permissions) end)
  $$;

-- Removed people keep their row, so the reference alone would let them back into projects.
create function app.is_member(person uuid) returns boolean
  language sql stable security definer set search_path = ''
  as $$
    select exists (select 1 from public.workspace_members m
                   where m.workspace_id = (select app.workspace_id()) and m.user_id = person and m.removed_at is null)
  $$;

-- The invitations that end when this person leaves or gets another role, for the events about it. Whoever changes or
-- leaves a membership need not have the right to see invitations.
create function app.open_invitations(person uuid) returns uuid[]
  language sql stable security definer set search_path = ''
  as $$
    select coalesce(array_agg(i.id order by i.id), '{}') from public.invitations i
    where i.workspace_id = (select app.workspace_id()) and i.invited_by = person and i.accepted_at is null and i.cancelled_at is null
      and (person = (select app.user_id()) or (select app.can('members.manage')))
  $$;

-- People a guest may know: those who take part in the same projects.
create function app.known_people() returns uuid[]
  language sql stable security definer set search_path = ''
  as $$
    with mine as materialized (select app.projects_with('project.read', true) as ids)
    select coalesce(array_agg(k.id), '{}') from (
      select app.user_id() as id
      union select pm.user_id from public.project_members pm where pm.project_id = any ((select ids from mine)::uuid[])
      union select t.assignee_id from public.tasks t where t.project_id = any ((select ids from mine)::uuid[]) and t.assignee_id is not null
      union select t.created_by from public.tasks t where t.project_id = any ((select ids from mine)::uuid[])
      union select m.user_id from public.workspace_members m
            where m.workspace_id = (select app.workspace_id())
              and exists (select 1 from public.comments c where c.project_id = any ((select ids from mine)::uuid[]) and c.author_id = m.user_id)
    ) k
  $$;

-- What an administrator may know about private projects: that they exist and who runs them.
create function app.private_projects() returns table (id uuid, key text, name text, managers uuid[])
  language sql stable security definer set search_path = ''
  as $$
    select p.id, p.key, p.name,
           array(select pm.user_id from public.project_members pm where pm.project_id = p.id and pm.role = 'manager')
    from public.projects p
    where (select app.can('projects.join')) and p.workspace_id = (select app.workspace_id())
      and p.visibility = 'private' and p.deleted_at is null
  $$;

create function app.may_create_workspace() returns boolean
  language sql stable security definer set search_path = ''
  as $$
    select exists (
      select 1 from auth.users u, auth.instance_settings s
      where u.id = (select app.user_id()) and u.deactivated_at is null
        and (u.is_instance_admin or s.who_creates_workspaces = 'everyone')
    )
  $$;

-- The server passes the names of types and statuses in the language of the person.
create function app.create_workspace(new_name text, new_slug text, type_names text[]) returns uuid
  language plpgsql security definer set search_path = ''
  as $$
  declare new_id uuid;
  begin
    if not app.may_create_workspace() then
      raise exception 'not allowed to create a workspace' using errcode = '42501';
    end if;
    insert into public.workspaces (name, slug) values (new_name, new_slug) returning id into new_id;
    insert into public.workspace_counters (workspace_id) values (new_id);
    insert into public.workspace_members (workspace_id, user_id, role) values (new_id, app.user_id(), 'owner');
    insert into public.task_types (workspace_id, name, icon, color, position, is_default)
      values (new_id, type_names[1], 'check', 'blue', 1, true), (new_id, type_names[2], 'bug', 'red', 2, false);   -- phase 2
    return new_id;
  end $$;

create function app.create_project(new_key text, new_name text, new_visibility text, new_default_role text, status_names text[]) returns uuid
  language plpgsql security definer set search_path = ''
  as $$
  declare new_id uuid; ws uuid := (select app.workspace_id());
  begin
    if not app.can('projects.create') then
      raise exception 'not allowed to create a project' using errcode = '42501';
    end if;
    insert into public.projects (workspace_id, key, name, visibility, default_role, created_by)
      values (ws, new_key, new_name, new_visibility, new_default_role, app.user_id()) returning id into new_id;
    insert into public.project_members (workspace_id, project_id, user_id, role)
      values (ws, new_id, app.user_id(), 'manager');
    insert into public.statuses (workspace_id, project_id, name, category, color, position) values
      (ws, new_id, status_names[1], 'todo', 'gray', 1), (ws, new_id, status_names[2], 'in_progress', 'blue', 2),
      (ws, new_id, status_names[3], 'done', 'green', 3);
    return new_id;
  end $$;

-- An administrator joins a private project. The server writes the audit event in the same transaction.
create function app.join_project(target uuid) returns void
  language plpgsql security definer set search_path = ''
  as $$
  begin
    if not app.can('projects.join') then
      raise exception 'not allowed to join' using errcode = '42501';
    end if;
    insert into public.project_members (workspace_id, project_id, user_id, role)
      select p.workspace_id, p.id, app.user_id(), 'manager'
      from public.projects p where p.id = target and p.workspace_id = (select app.workspace_id()) and p.visibility = 'private' and p.deleted_at is null
      on conflict (project_id, user_id) do update set role = 'manager', role_id = null;
  end $$;

create function app.leave_workspace() returns void
  language sql security definer set search_path = ''
  as $$
    update public.workspace_members set removed_at = now()
    where workspace_id = (select app.workspace_id()) and user_id = (select app.user_id())
  $$;

-- Whoever changes a membership: a workspace always keeps an owner who can sign in, people who leave lose their project
-- roles, and the open invitations of somebody who leaves or gets another role end.
create function app.member_after_change() returns trigger
  language plpgsql security definer set search_path = ''
  as $$
  begin
    if old.role = 'owner' and old.removed_at is null and (new.role <> 'owner' or new.removed_at is not null) then
      perform 1 from public.workspaces w where w.id = new.workspace_id for update;   -- two owners cannot leave at once
      if not exists (select 1 from public.workspace_members m join auth.users u on u.id = m.user_id
                     where m.workspace_id = new.workspace_id and m.role = 'owner' and m.removed_at is null
                       and u.deactivated_at is null and u.deleted_at is null) then
        raise exception 'a workspace needs an owner' using errcode = '23514';
      end if;
    end if;
    if new.removed_at is not null and old.removed_at is null then
      delete from public.project_members where workspace_id = new.workspace_id and user_id = new.user_id;
    end if;
    if new.removed_at is not null or new.role <> 'owner' and (new.role, new.role_id) is distinct from (old.role, old.role_id) then
      update public.invitations set cancelled_at = now()      -- nobody comes back through an invitation of their own
        where workspace_id = new.workspace_id and invited_by = new.user_id and accepted_at is null and cancelled_at is null;
    end if;
    return null;
  end $$;
create trigger member_after_change after update on workspace_members
  for each row execute function app.member_after_change();

-- The same for a project: whoever leaves it or gets a lower role there must not come back through an invitation of their own.
create function app.project_member_after_change() returns trigger
  language plpgsql security definer set search_path = ''
  as $$
  begin
    if tg_op = 'DELETE' or new.role <> 'manager' and (new.role, new.role_id) is distinct from (old.role, old.role_id) then
      update public.invitations set cancelled_at = now()
        where workspace_id = old.workspace_id and project_id = old.project_id and invited_by = old.user_id
          and accepted_at is null and cancelled_at is null;
    end if;
    return null;
  end $$;
create trigger project_member_after_change after update or delete on project_members
  for each row execute function app.project_member_after_change();

-- And for everybody who holds a role that loses a permission.
create function app.role_after_change() returns trigger
  language plpgsql security definer set search_path = ''
  as $$
  begin
    update public.invitations i set cancelled_at = now()
      where i.workspace_id = new.workspace_id and i.accepted_at is null and i.cancelled_at is null
        and (exists (select 1 from public.workspace_members m
                     where m.workspace_id = i.workspace_id and m.user_id = i.invited_by and m.role_id = new.id)
             or exists (select 1 from public.project_members pm
                        where pm.project_id = i.project_id and pm.user_id = i.invited_by and pm.role_id = new.id));
    return null;
  end $$;
create trigger role_after_change after update on roles for each row
  when (not old.permissions <@ new.permissions) execute function app.role_after_change();

-- Hands out task numbers without gaps in order. The row lock makes parallel requests wait their turn.
create function app.take_task_numbers(target uuid, how_many int) returns int
  language plpgsql security definer set search_path = ''
  as $$
  declare first_number int;
  begin
    if how_many not between 1 and 1000 or not (target = any (app.projects_with('tasks.create'))) then
      raise exception 'not allowed to add tasks here' using errcode = '42501';
    end if;
    update public.projects set next_number = next_number + how_many
      where id = target returning next_number - how_many into first_number;
    return first_number;
  end $$;

-- Hands out the numbers of events and answers the last one. The row stays locked until the commit, which puts all changes
-- of a workspace in one order. A request may only move the counter forward, and only in its own workspace.
create function app.take_event_numbers(target uuid, how_many int) returns bigint
  language plpgsql security definer set search_path = ''
  as $$
  declare last_number bigint;
  begin
    if how_many between 1 and 1000 then
      update public.workspace_counters set last_seq = last_seq + how_many
        where workspace_id = target and workspace_id = (select app.workspace_id()) returning last_seq into last_number;
    end if;
    if last_number is null then
      raise exception 'not allowed to add events here' using errcode = '42501';
    end if;
    return last_number;
  end $$;

-- What feed.Add calls. Sign-in and jobs work without a chosen workspace; they have the right to change the counter itself.
create function app.next_event_number(target uuid, how_many int) returns bigint
  language plpgsql set search_path = ''
  as $$
  declare last_number bigint;
  begin
    if current_user = 'taskpro_app' then return app.take_event_numbers(target, how_many); end if;
    update public.workspace_counters set last_seq = last_seq + how_many where workspace_id = target returning last_seq into strict last_number;
    return last_number;
  end $$;

-- Text search. The rules below would stop PostgreSQL from using the search index, because the
-- operator @@ is not marked leakproof, so this function applies the same limits itself.
-- Working out how well a text fits is the expensive part, so a very common word ranks only its 2,000 newest hits.
create function app.search_tasks(wanted tsquery, max_rows int, only_project uuid default null)
  returns table (task_id uuid, score real)
  language sql stable security definer set search_path = ''
  set plan_cache_mode = force_custom_plan             -- a plan made without knowing the words took 1.6 seconds instead of 26 ms
  as $$
    with task_hits as (
      select t.id, t.search from public.tasks t
      where t.workspace_id = (select app.workspace_id())
        and t.project_id = any ((select app.projects_with('project.read', true))::uuid[])
        and (only_project is null or t.project_id = only_project)
        and t.deleted_at is null and t.search @@ wanted
      order by t.id desc limit 2000
    ), comment_hits as (
      select c.task_id, c.search from public.comments c
      join public.tasks t on t.id = c.task_id and t.deleted_at is null
      where c.workspace_id = (select app.workspace_id())
        and c.project_id = any ((select app.projects_with('project.read', true))::uuid[])
        and (only_project is null or c.project_id = only_project)
        and c.search @@ wanted
      order by c.id desc limit 2000
    ), hits as (
      select id, ts_rank(search, wanted) as score from task_hits
      union all
      select task_id, ts_rank(search, wanted) * 0.5 from comment_hits
    )
    select h.id, max(h.score)::real from hits h
    group by h.id order by max(h.score) desc, h.id desc limit least(max_rows, 100)
  $$;

-- A webhook gets a new secret and the old one stays valid for a day, so that receivers can change over.
-- Requests may write secrets but not read them, so moving one needs a function.
create function app.replace_webhook_secret(target uuid, new_secret bytea) returns void
  language sql security definer set search_path = ''
  as $$
    update public.webhooks w
       set old_secret_sealed = w.secret_sealed, old_secret_until = now() + interval '24 hours',
           secret_sealed = new_secret, updated_at = now()
     where w.id = target and w.workspace_id = (select app.workspace_id())
       and case when w.project_id is null then app.can('webhooks.manage') else w.project_id = any (app.projects_with('project.manage')) end
  $$;

-- Phase 4. Numbers for the administrator of the installation, who may not read what is in a workspace.
create function app.workspace_sizes() returns table (workspace_id uuid, people bigint, tasks bigint, file_bytes numeric)
  language sql stable security definer set search_path = ''
  as $$
    select w.id,
           (select count(*) from public.workspace_members m where m.workspace_id = w.id and m.removed_at is null),
           (select count(*) from public.tasks t where t.workspace_id = w.id and t.deleted_at is null),
           (select coalesce(sum(f.size_bytes), 0) from public.files f where f.workspace_id = w.id and f.deleted_at is null)
    from public.workspaces w
    where exists (select 1 from auth.users u where u.id = (select app.user_id()) and u.is_instance_admin and u.deactivated_at is null)
  $$;

-- Phase 5. A phone asks for one notification and knows only its id. This tells the server which workspace to
-- choose; after that the access rules decide as always.
create function app.notification_workspace(target uuid) returns uuid
  language sql stable security definer set search_path = ''
  as $$ select n.workspace_id from public.notifications n where n.id = target and n.user_id = (select app.user_id()) $$;

-- Keeps version, updated_at and completed_at right, whoever writes the task.
-- Two things touch many tasks without being an edit: spreading out the manual order again, and giving a
-- status another category. The server sets app.not_an_edit for those.
create function app.task_before_write() returns trigger
  language plpgsql set search_path = ''
  as $$
  declare category text;
  begin
    if tg_op = 'UPDATE' and current_setting('app.not_an_edit', true) is distinct from 'on' then
      new.version := old.version + 1;
      new.updated_at := now();
    end if;
    if tg_op = 'INSERT' or new.status_id is distinct from old.status_id then
      select s.category into category from public.statuses s where s.id = new.status_id;
      new.completed_at := case when category in ('done', 'cancelled') then coalesce(new.completed_at, now()) end;
    end if;
    return new;
  end $$;
create trigger task_before_write before insert or update on tasks
  for each row execute function app.task_before_write();

-- The nightly job deletes for good what was deleted long enough ago, so nobody may choose that moment, and nobody may
-- restore what it may have begun to delete. The clock is read after waiting for the job, not at the start.
-- The name of the trigger puts it before the guards.
create function app.deletion_time() returns trigger
  language plpgsql set search_path = ''
  as $$
  begin
    if new.deleted_at is not null then
      new.deleted_at := coalesce(old.deleted_at, now());
    elsif tg_table_name <> 'files' and old.deleted_at < clock_timestamp() - interval '30 days' then
      raise exception 'this was deleted more than 30 days ago and cannot be restored' using errcode = '42501';
    end if;
    if tg_table_name = 'tasks' then
      new.deleted_by := case when new.deleted_at is null then null when old.deleted_at is null then app.user_id() else old.deleted_by end;
    end if;
    return new;
  end $$;
create trigger deletion_time before update on workspaces for each row
  when (new.deleted_at is distinct from old.deleted_at) execute function app.deletion_time();
create trigger deletion_time before update on projects for each row
  when (new.deleted_at is distinct from old.deleted_at) execute function app.deletion_time();
create trigger deletion_time before update on files for each row
  when (new.deleted_at is distinct from old.deleted_at) execute function app.deletion_time();
create trigger deletion_time before update on tasks for each row
  when ((new.deleted_at, new.deleted_by) is distinct from (old.deleted_at, old.deleted_by)) execute function app.deletion_time();

create function app.comment_edited() returns trigger
  language plpgsql set search_path = ''
  as $$ begin new.edited_at := now(); return new; end $$;
create trigger comment_edited before update on comments for each row
  when (new.body is distinct from old.body) execute function app.comment_edited();

-- The access rules decide by row, not by column. These columns need a permission of their own.
-- Only changes made by requests are checked; jobs and the sign-in part have other limits.
create function app.guard_change() returns trigger
  language plpgsql set search_path = ''
  as $$
  declare allowed boolean;
  begin
    if current_user <> 'taskpro_app' then return new; end if;
    if tg_argv[0] = 'workspace.delete' then
      allowed := app.can('workspace.delete');
    elsif tg_argv[0] = 'project.delete' then
      allowed := new.id = any (app.projects_with('project.delete', true)) or new.id = any (app.deleted_projects());
    elsif tg_argv[0] = 'project.members' then          -- nobody gives everybody, and so themselves, more than they have
      allowed := exists (select 1 from app.project_access() a
                         where a.project_id = new.id and 'project.members' = any (a.permissions) and not a.deleted
                           and (new.visibility = 'private' or app.fixed_role(new.default_role) <@ a.permissions));
    elsif tg_table_name = 'projects' then
      allowed := new.id = any (app.projects_with(tg_argv[0], true));
    else
      allowed := new.project_id = any (app.projects_with(tg_argv[0]))
        and (tg_argv[0] = 'tasks.create' or old.project_id = any (app.projects_with(tg_argv[0])));   -- moved and binned at once
    end if;
    if not allowed then raise exception 'needs %', tg_argv[0] using errcode = '42501'; end if;
    return new;
  end $$;
create trigger guard_delete before update on workspaces for each row
  when (new.deleted_at is distinct from old.deleted_at) execute function app.guard_change('workspace.delete');
create trigger guard_delete before update on projects for each row
  when (new.deleted_at is distinct from old.deleted_at) execute function app.guard_change('project.delete');
create trigger guard_access before update on projects for each row
  when (new.visibility is distinct from old.visibility or new.default_role is distinct from old.default_role)
  execute function app.guard_change('project.members');
create trigger guard_settings before update on projects for each row
  when ((new.name, new.description, new.archived_at) is distinct from (old.name, old.description, old.archived_at))
  execute function app.guard_change('project.manage');

-- An archived project can be taken out of the archive or deleted, with nothing else in the same statement. The guards
-- above say who may do it.
create function app.guard_archived() returns trigger
  language plpgsql set search_path = ''
  as $$
  declare was jsonb := to_jsonb(old) - 'updated_at'; becomes jsonb := to_jsonb(new) - 'updated_at';
  begin
    if current_user <> 'taskpro_app' or new.archived_at is null and was - 'archived_at' = becomes - 'archived_at'
       or new.deleted_at is distinct from old.deleted_at and was - 'deleted_at' = becomes - 'deleted_at' then
      return new;
    end if;
    raise exception 'an archived project cannot be changed' using errcode = '42501';
  end $$;
create trigger guard_archived before update on projects for each row
  when (old.archived_at is not null) execute function app.guard_archived();

create trigger guard_delete before update on tasks for each row
  when (new.deleted_at is distinct from old.deleted_at) execute function app.guard_change('tasks.delete');
create trigger guard_move before update on tasks for each row
  when (new.project_id is distinct from old.project_id) execute function app.guard_change('tasks.create');

-- Names of people the reader may know. Guests see only people who take part in their projects, and no addresses.
-- Whoever has left keeps a name here for old tasks, but their address is no longer the business of this workspace.
create view people with (security_barrier = true) as
  select u.id, u.name, u.avatar_key, m.role, m.role_id, m.removed_at, u.deactivated_at,
         case when m.removed_at is null and (select app.can('members.read')) then u.email end as email
  from auth.users u
  join workspace_members m on m.user_id = u.id
  where m.workspace_id = (select app.workspace_id())
    and ((select app.is_full_member()) or u.id = any ((select app.known_people())::uuid[]));

-- ───────────────────────────── 10. Access rules ─────────────────────────────
-- "(select f())" makes PostgreSQL call the function once per query instead of once per row.

alter table workspaces            enable row level security;
alter table workspace_counters    enable row level security;
alter table roles                 enable row level security;
alter table workspace_members     enable row level security;
alter table invitations           enable row level security;
alter table projects              enable row level security;
alter table project_members       enable row level security;
alter table statuses              enable row level security;
alter table task_types            enable row level security;
alter table tasks                 enable row level security;
alter table task_aliases          enable row level security;
alter table labels                enable row level security;
alter table task_labels           enable row level security;
alter table task_watchers         enable row level security;
alter table comments              enable row level security;
alter table task_links            enable row level security;
alter table files                 enable row level security;
alter table custom_fields         enable row level security;
alter table project_fields        enable row level security;
alter table views                 enable row level security;
alter table events                enable row level security;
alter table notifications         enable row level security;
alter table notification_settings enable row level security;
alter table idempotency_keys      enable row level security;
alter table imports               enable row level security;
alter table import_items          enable row level security;
alter table exports               enable row level security;
alter table webhooks              enable row level security;
alter table webhook_deliveries    enable row level security;

-- No reading rule may test deleted_at itself: PostgreSQL applies reading rules to the changed row as well,
-- so nobody could delete anything. The functions look at the state before the change.
create policy app_read   on workspaces for select to taskpro_app
  using (id = any ((select app.my_workspaces())::uuid[]));
create policy app_change on workspaces for update to taskpro_app
  using (id = (select app.workspace_id()) and (select app.can('workspace.manage')));

create policy app_read on workspace_counters for select to taskpro_app
  using (workspace_id = (select app.workspace_id()));

create policy app_read   on roles for select to taskpro_app
  using (workspace_id = (select app.workspace_id()));
create policy app_use    on roles for all to taskpro_app                     -- own roles never hold more than their maker has
  using (workspace_id = (select app.workspace_id()) and (select app.can('roles.manage'))
         and case scope when 'workspace' then permissions <@ (select app.my_permissions())   -- a project role may reach into
                        else (select app.can('projects.manage_open')) and (select app.can('projects.join')) end);   -- private projects

create policy app_read   on workspace_members for select to taskpro_app
  using (workspace_id = (select app.workspace_id())
         and ((select app.can('members.read')) or user_id = (select app.user_id())));
create policy app_change on workspace_members for update to taskpro_app      -- administrators cannot touch owners;
  using (removed_at is null and workspace_id = (select app.workspace_id())    -- who has left comes back only by accepting an invitation
         and (select app.can('members.manage')) and app.may_give(role, role_id))
  with check (workspace_id = (select app.workspace_id()) and (select app.can('members.manage')) and app.may_give(role, role_id));

create policy app_read   on invitations for select to taskpro_app
  using (workspace_id = (select app.workspace_id()) and (select app.can('invitations.manage')));
create policy app_add    on invitations for insert to taskpro_app            -- into a project only by those who manage its people
  with check (workspace_id = (select app.workspace_id()) and (select app.can('invitations.manage'))
              and invited_by = (select app.user_id()) and app.may_give(role, null)
              and (project_id is null or app.may_give_in(project_id, project_role, null)));
create policy app_change on invitations for update to taskpro_app            -- anybody here may cancel; one that stays open
  using (workspace_id = (select app.workspace_id()) and (select app.can('invitations.manage')))   -- must be theirs to give
  with check (workspace_id = (select app.workspace_id()) and (select app.can('invitations.manage'))
              and (cancelled_at is not null or app.may_give(role, null)
                                               and (project_id is null or app.may_give_in(project_id, project_role, null))));

create policy app_read   on projects for select to taskpro_app
  using (id = any ((select app.projects_with('project.read', true))::uuid[]) or id = any ((select app.deleted_projects())::uuid[]));
create policy app_change on projects for update to taskpro_app
  using (id = any ((select app.projects_with('project.members', true))::uuid[])
         or id = any ((select app.projects_with('project.delete', true))::uuid[])
         or id = any ((select app.projects_with('project.manage', true))::uuid[]) or id = any ((select app.deleted_projects())::uuid[]));

create policy app_read   on project_members for select to taskpro_app
  using (project_id = any ((select app.projects_with('project.read', true))::uuid[]));
create policy app_add    on project_members for insert to taskpro_app
  with check (app.may_give_in(project_id, role, role_id) and app.is_member(user_id));
create policy app_change on project_members for update to taskpro_app
  using (app.may_give_in(project_id, role, role_id));
create policy app_remove on project_members for delete to taskpro_app
  using (user_id = (select app.user_id()) and project_id = any ((select app.projects_with('project.read', true))::uuid[])   -- leaving
         or app.may_give_in(project_id, role, role_id));

create policy app_read   on statuses for select to taskpro_app
  using (project_id = any ((select app.projects_with('project.read', true))::uuid[]));
create policy app_add    on statuses for insert to taskpro_app
  with check (project_id = any ((select app.projects_with('project.manage'))::uuid[]));
create policy app_change on statuses for update to taskpro_app
  using (project_id = any ((select app.projects_with('project.manage'))::uuid[]));
create policy app_remove on statuses for delete to taskpro_app
  using (project_id = any ((select app.projects_with('project.manage'))::uuid[]));

create policy app_read   on task_types for select to taskpro_app
  using (workspace_id = (select app.workspace_id()));
create policy app_add    on task_types for insert to taskpro_app
  with check (workspace_id = (select app.workspace_id()) and (select app.can('types.manage')));
create policy app_change on task_types for update to taskpro_app
  using (workspace_id = (select app.workspace_id()) and (select app.can('types.manage')));

create policy app_read   on tasks for select to taskpro_app
  using (project_id = any ((select app.projects_with('project.read', true))::uuid[]));
create policy app_add    on tasks for insert to taskpro_app
  with check (created_by = (select app.user_id()) and project_id = any ((select app.projects_with('tasks.create'))::uuid[]));
create policy app_change on tasks for update to taskpro_app
  using (project_id = any ((select app.projects_with('tasks.edit'))::uuid[]))
  with check (project_id = any ((select app.projects_with('tasks.edit'))::uuid[])                   -- moving to another project
              or project_id = any ((select app.projects_with('tasks.create'))::uuid[]));            -- needs this one there: guard_move

create policy app_read on task_aliases for select to taskpro_app
  using (project_id = any ((select app.projects_with('project.read', true))::uuid[]));
create policy app_add  on task_aliases for insert to taskpro_app
  with check (project_id = any ((select app.projects_with('tasks.create'))::uuid[])
              or project_id = any ((select app.projects_with('tasks.edit'))::uuid[]));

create policy app_read   on labels for select to taskpro_app                 -- guests: only labels used in their projects
  using (workspace_id = (select app.workspace_id())
         and ((select app.is_full_member()) or id in (select tl.label_id from task_labels tl)));
create policy app_add    on labels for insert to taskpro_app
  with check (workspace_id = (select app.workspace_id()) and (select app.can('labels.create')));
create policy app_change on labels for update to taskpro_app
  using (workspace_id = (select app.workspace_id()) and (select app.can('labels.manage')));
create policy app_remove on labels for delete to taskpro_app
  using (workspace_id = (select app.workspace_id()) and (select app.can('labels.manage')));

create policy app_read   on task_labels for select to taskpro_app
  using (project_id = any ((select app.projects_with('project.read', true))::uuid[]));
create policy app_add    on task_labels for insert to taskpro_app
  with check (project_id = any ((select app.projects_with('tasks.create'))::uuid[])
              or project_id = any ((select app.projects_with('tasks.edit'))::uuid[]));
create policy app_remove on task_labels for delete to taskpro_app
  using (project_id = any ((select app.projects_with('tasks.edit'))::uuid[]));

create policy app_read   on task_watchers for select to taskpro_app
  using (project_id = any ((select app.projects_with('project.read', true))::uuid[]));
create policy app_add    on task_watchers for insert to taskpro_app
  with check (project_id = any ((select app.projects_with('tasks.create'))::uuid[])
              or project_id = any ((select app.projects_with('tasks.edit'))::uuid[])
              or (user_id = (select app.user_id()) and project_id = any ((select app.projects_with('project.read'))::uuid[])));
create policy app_change on task_watchers for update to taskpro_app
  using (user_id = (select app.user_id()) and project_id = any ((select app.projects_with('project.read'))::uuid[]));

create policy app_read   on comments for select to taskpro_app
  using (project_id = any ((select app.projects_with('project.read', true))::uuid[]));
create policy app_add    on comments for insert to taskpro_app
  with check (author_id = (select app.user_id()) and project_id = any ((select app.projects_with('comments.write'))::uuid[]));
create policy app_change on comments for update to taskpro_app
  using (author_id = (select app.user_id()) and project_id = any ((select app.projects_with('comments.write'))::uuid[]));
create policy app_remove on comments for delete to taskpro_app
  using ((author_id = (select app.user_id()) and project_id = any ((select app.projects_with('comments.write'))::uuid[]))
         or project_id = any ((select app.projects_with('comments.moderate'))::uuid[]));

create policy app_read   on task_links for select to taskpro_app             -- hidden unless both ends are visible
  using (from_project_id = any ((select app.projects_with('project.read', true))::uuid[])
         and to_project_id = any ((select app.projects_with('project.read', true))::uuid[]));
create policy app_add    on task_links for insert to taskpro_app
  with check (created_by = (select app.user_id())
              and from_project_id = any ((select app.projects_with('project.read'))::uuid[])
              and to_project_id = any ((select app.projects_with('project.read'))::uuid[])
              and (from_project_id = any ((select app.projects_with('tasks.edit'))::uuid[])
                   or to_project_id = any ((select app.projects_with('tasks.edit'))::uuid[])));
create policy app_remove on task_links for delete to taskpro_app
  using (from_project_id = any ((select app.projects_with('project.read'))::uuid[])
         and to_project_id = any ((select app.projects_with('project.read'))::uuid[])
         and (from_project_id = any ((select app.projects_with('tasks.edit'))::uuid[])
              or to_project_id = any ((select app.projects_with('tasks.edit'))::uuid[])));

create policy app_read   on files for select to taskpro_app
  using (workspace_id = (select app.workspace_id())
         and (project_id = any ((select app.projects_with('project.read', true))::uuid[])
              or (project_id is null and uploaded_by = (select app.user_id()))));
create policy app_add    on files for insert to taskpro_app
  with check (workspace_id = (select app.workspace_id()) and uploaded_by = (select app.user_id())
              and (project_id is null or project_id = any ((select app.projects_with('files.write'))::uuid[])));
create policy app_change on files for update to taskpro_app
  using (workspace_id = (select app.workspace_id())
         and ((uploaded_by = (select app.user_id()) and (project_id is null or project_id = any ((select app.projects_with('files.write'))::uuid[])))
              or project_id = any ((select app.projects_with('comments.moderate'))::uuid[])));

create policy app_read   on custom_fields for select to taskpro_app          -- guests: only fields of their projects
  using (workspace_id = (select app.workspace_id())
         and ((select app.is_full_member()) or id in (select pf.field_id from project_fields pf)));
create policy app_add    on custom_fields for insert to taskpro_app
  with check (workspace_id = (select app.workspace_id()) and (select app.can('fields.manage')));
create policy app_change on custom_fields for update to taskpro_app
  using (workspace_id = (select app.workspace_id()) and (select app.can('fields.manage')));

create policy app_read   on project_fields for select to taskpro_app
  using (project_id = any ((select app.projects_with('project.read', true))::uuid[]));
create policy app_add    on project_fields for insert to taskpro_app
  with check (project_id = any ((select app.projects_with('project.manage'))::uuid[]));
create policy app_change on project_fields for update to taskpro_app
  using (project_id = any ((select app.projects_with('project.manage'))::uuid[]));
create policy app_remove on project_fields for delete to taskpro_app
  using (project_id = any ((select app.projects_with('project.manage'))::uuid[]));

create policy app_read   on views for select to taskpro_app
  using (workspace_id = (select app.workspace_id())
         and (owner_id = (select app.user_id())
              or (shared and case when project_id is null then (select app.is_full_member())
                                  else project_id = any ((select app.projects_with('project.read', true))::uuid[]) end)));
create policy app_own    on views for all to taskpro_app
  using (workspace_id = (select app.workspace_id()) and owner_id = (select app.user_id()) and (select app.can('views.own')))
  with check (workspace_id = (select app.workspace_id()) and owner_id = (select app.user_id()) and (select app.can('views.own'))
              and (project_id is null or project_id = any ((select app.projects_with('project.read'))::uuid[])));

create policy app_read on events for select to taskpro_app
  using (workspace_id = (select app.workspace_id())
         and (case audience
                when 'project' then project_id = any ((select app.projects_with('project.read', true))::uuid[])
                when 'workspace' then true                                   -- guests too: such events carry no names
                when 'members' then (select app.is_full_member())
                when 'person' then person_id = (select app.user_id())
                else false end
              or (is_audit and (select app.can('audit.read')))));
create policy app_add  on events for insert to taskpro_app
  with check (workspace_id = (select app.workspace_id()) and actor_id = (select app.user_id())
              and (project_id is null or project_id = any ((select app.projects_with('project.read', true))::uuid[])
                   or project_id = any ((select app.deleted_projects())::uuid[])));   -- so the event of leaving comes before leaving

create policy app_read   on notifications for select to taskpro_app
  using (workspace_id = (select app.workspace_id()) and user_id = (select app.user_id())
         and (project_id is null or project_id = any ((select app.projects_with('project.read', true))::uuid[])));
create policy app_change on notifications for update to taskpro_app
  using (workspace_id = (select app.workspace_id()) and user_id = (select app.user_id()));

create policy app_own on notification_settings for all to taskpro_app
  using (workspace_id = (select app.workspace_id()) and user_id = (select app.user_id()));

create policy app_own on idempotency_keys for all to taskpro_app
  using (user_id = (select app.user_id()));

create policy app_use on imports for all to taskpro_app
  using (workspace_id = (select app.workspace_id()) and (select app.can('imports.run')));
create policy app_author on imports as restrictive for insert to taskpro_app with check (created_by = (select app.user_id()));
create policy app_read on import_items for select to taskpro_app
  using (workspace_id = (select app.workspace_id()) and (select app.can('imports.run')));

create policy app_own on exports for all to taskpro_app                      -- who loses the right loses the finished file too
  using (user_id = (select app.user_id())
         and case kind
               when 'personal'  then workspace_id is null
               when 'project'   then workspace_id = (select app.workspace_id()) and project_id = any ((select app.projects_with('project.export', true))::uuid[])
               when 'workspace' then workspace_id = (select app.workspace_id()) and (select app.can('workspace.export'))
               else workspace_id = (select app.workspace_id()) and (select app.can('audit.read')) end);

create policy app_use on webhooks for all to taskpro_app
  using (workspace_id = (select app.workspace_id())
         and case when project_id is null then (select app.can('webhooks.manage'))
                  else project_id = any ((select app.projects_with('project.manage'))::uuid[]) end);
create policy app_author on webhooks as restrictive for insert to taskpro_app with check (created_by = (select app.user_id()));
create policy app_read on webhook_deliveries for select to taskpro_app
  using (webhook_id in (select w.id from webhooks w));                       -- limited by the rule on webhooks
create policy app_retry on webhook_deliveries for update to taskpro_app
  using (webhook_id in (select w.id from webhooks w));

-- Sign-in and invitations touch these tables before the person belongs to a workspace.
create policy auth_use on workspaces         for select to taskpro_auth using (true);
create policy auth_restore on workspaces     for update to taskpro_auth using (true);          -- by an instance administrator
create policy auth_use on workspace_counters for all    to taskpro_auth using (true);
create policy auth_use on roles              for select to taskpro_auth using (true);
create policy auth_use on workspace_members  for all    to taskpro_auth using (true);
create policy auth_use on invitations        for all    to taskpro_auth using (true);
create policy auth_use on projects           for select to taskpro_auth using (true);
create policy auth_use on project_members    for insert to taskpro_auth with check (true);
create policy auth_use on events             for insert to taskpro_auth with check (true);

-- Background jobs work for every workspace.
create policy worker_use on workspaces            for all to taskpro_worker using (true);
create policy worker_use on workspace_counters    for all to taskpro_worker using (true);
create policy worker_use on roles                 for all to taskpro_worker using (true);
create policy worker_use on workspace_members     for all to taskpro_worker using (true);
create policy worker_use on invitations           for all to taskpro_worker using (true);
create policy worker_use on projects              for all to taskpro_worker using (true);
create policy worker_use on project_members       for all to taskpro_worker using (true);
create policy worker_use on statuses              for all to taskpro_worker using (true);
create policy worker_use on task_types            for all to taskpro_worker using (true);
create policy worker_use on tasks                 for all to taskpro_worker using (true);
create policy worker_use on task_aliases          for all to taskpro_worker using (true);
create policy worker_use on labels                for all to taskpro_worker using (true);
create policy worker_use on task_labels           for all to taskpro_worker using (true);
create policy worker_use on task_watchers         for all to taskpro_worker using (true);
create policy worker_use on comments              for all to taskpro_worker using (true);
create policy worker_use on task_links            for all to taskpro_worker using (true);
create policy worker_use on files                 for all to taskpro_worker using (true);
create policy worker_use on custom_fields         for all to taskpro_worker using (true);
create policy worker_use on project_fields        for all to taskpro_worker using (true);
create policy worker_use on views                 for all to taskpro_worker using (true);
create policy worker_read  on events for select to taskpro_worker using (true);
create policy worker_add   on events for insert to taskpro_worker with check (true);
create policy worker_blank on events for update to taskpro_worker using (true);            -- the grant allows the ip column only
create policy worker_purge on events for delete to taskpro_worker using (not is_audit);    -- audit entries cannot be deleted
create policy worker_use on notifications         for all to taskpro_worker using (true);
create policy worker_use on notification_settings for all to taskpro_worker using (true);
create policy worker_use on idempotency_keys      for all to taskpro_worker using (true);
create policy worker_use on imports               for all to taskpro_worker using (true);
create policy worker_use on import_items          for all to taskpro_worker using (true);
create policy worker_use on exports               for all to taskpro_worker using (true);
create policy worker_use on webhooks              for all to taskpro_worker using (true);
create policy worker_use on webhook_deliveries    for all to taskpro_worker using (true);

-- ───────────────────────────── 11. Grants ─────────────────────────────
-- Rules decide which rows a role may touch; grants decide which tables, columns and actions.

grant usage on schema public, app, river to taskpro_app, taskpro_auth, taskpro_worker;
grant usage on schema auth to taskpro_auth, taskpro_worker;

revoke execute on all functions in schema app from public;
grant execute on all functions in schema app to taskpro_app, taskpro_worker;   -- the worker asks the same functions who may see what
grant execute on function app.user_id(), app.workspace_id(), app.create_workspace(text, text, text[]), app.workspace_sizes(),
  app.next_event_number(uuid, int) to taskpro_auth;

grant select on people to taskpro_app;
grant select on workspaces, workspace_members, projects to taskpro_app;
grant update (name, slug, members_create_projects, members_create_tokens, updated_at, deleted_at) on workspaces to taskpro_app;
grant update (role, role_id, removed_at) on workspace_members to taskpro_app;
grant update (name, description, visibility, default_role, updated_at, archived_at, deleted_at) on projects to taskpro_app;   -- not the key
grant select on workspace_counters to taskpro_app;                           -- app.take_event_numbers moves it
grant select, insert on invitations to taskpro_app;
grant update (last_sent_at, expires_at, cancelled_at) on invitations to taskpro_app;
grant select, insert, update on task_types, custom_fields to taskpro_app;
-- Who wrote something and when stays as it was. What is missing here is set by the database or by jobs.
grant select on tasks, files, exports, comments to taskpro_app;
grant insert (id, workspace_id, project_id, number, type_id, status_id, parent_id, title, description, priority, assignee_id, start_date, due_date,
  rank, custom, created_by) on tasks to taskpro_app;
grant insert (id, workspace_id, project_id, task_id, comment_id, uploaded_by, name, content_type, size_bytes, sha256, storage_key, width, height) on files to taskpro_app;
grant insert (workspace_id, user_id, kind, project_id) on exports to taskpro_app;
grant insert (id, workspace_id, project_id, task_id, author_id, body), update (body), delete on comments to taskpro_app;
grant update (project_id, number, type_id, status_id, parent_id, title, description, priority, assignee_id, start_date, due_date, rank, custom,
  deleted_at, deleted_by) on tasks to taskpro_app;
grant update (project_id, task_id, comment_id, deleted_at) on files to taskpro_app;
grant select, insert, update (role, role_id), delete on project_members to taskpro_app;
grant select, insert, update, delete on statuses, labels, project_fields, views,
  notification_settings, idempotency_keys, roles to taskpro_app;
grant select, insert, delete on task_labels, task_links to taskpro_app;
grant select, insert, update (stopped) on task_watchers to taskpro_app;
grant select, insert on task_aliases to taskpro_app;
grant select (workspace_id, seq, created_at, kind, audience, is_audit, project_id, task_id, person_id, actor_id, via, subject_id, subject_version,
  data, request_id) on events to taskpro_app;                                -- not the internet addresses
grant insert (workspace_id, seq, kind, audience, is_audit, project_id, task_id, person_id, actor_id, via, subject_id, subject_version,
  data, request_id, ip) on events to taskpro_app;                            -- never update or delete: history cannot be rewritten
grant select on notifications, import_items to taskpro_app;
grant update (read_at) on notifications to taskpro_app;
grant select on webhook_deliveries to taskpro_app;
grant update (state, finished_at) on webhook_deliveries to taskpro_app;
-- Sealed secrets can be written but not read back by requests.
grant insert, delete on webhooks to taskpro_app;
grant update (project_id, url, secret_sealed, event_kinds, enabled, failing_since, updated_at) on webhooks to taskpro_app;
grant select (id, workspace_id, project_id, url, event_kinds, enabled, failing_since, created_by, created_at, updated_at) on webhooks to taskpro_app;
grant insert (workspace_id, source, options, mapping, credentials_sealed, created_by) on imports to taskpro_app;
grant update (state, options, mapping, credentials_sealed) on imports to taskpro_app;
grant select (id, workspace_id, source, state, options, mapping, total, done, failed, created_by, created_at, finished_at) on imports to taskpro_app;

grant select, insert, update, delete on all tables in schema auth to taskpro_auth;
grant select on workspaces, projects, roles to taskpro_auth;
grant update (deleted_at) on workspaces to taskpro_auth;
grant select, update on workspace_counters, invitations to taskpro_auth;
grant select, insert, update on workspace_members to taskpro_auth;
grant insert on project_members, events to taskpro_auth;

grant select, insert, update, delete on all tables in schema public to taskpro_worker;
revoke insert, update, delete on goose_db_version from taskpro_worker; -- it only reads the version
revoke update on events from taskpro_worker;
grant update (ip) on events to taskpro_worker;                               -- blanked after security_log_days
grant select (id, email, name, locale, timezone, is_instance_admin, deactivated_at, deleted_at) on auth.users to taskpro_worker;
grant select on auth.instance_settings to taskpro_worker;
grant select, update, delete on auth.devices to taskpro_worker;
grant select (id, user_id, expires_at, token_expires_at, ended_at), delete on auth.sessions to taskpro_worker;
grant select, delete on auth.email_tokens, auth.throttles, auth.security_events, auth.auth_codes, auth.refresh_tokens to taskpro_worker;

-- +goose StatementEnd
