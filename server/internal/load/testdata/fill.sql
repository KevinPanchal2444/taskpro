-- One workspace with 250 people and as many tasks as load.size() says. For every task there are three comments, ten events
-- and, in the size of the plan, the proportions of a team that has used Taskpro for three years. Ids are made from names, so
-- that the program knows them.
select setseed(0.42);
create function load.id(name text) returns uuid language sql immutable as $$ select md5(name)::uuid $$;
create function load.at(moment timestamptz) returns uuid language sql volatile as $$ select uuidv7(moment - now()) $$;
-- As in a language, the first word is in almost every text and the last ones in very few.
create function load.words(n int) returns text language sql volatile as
  $$ select string_agg('word' || floor(power(20000, random()))::int, ' ') from generate_series(1, n) $$;

update auth.instance_settings set setup_completed_at = now();
insert into auth.instance_settings (setup_completed_at) select now() where not exists (select from auth.instance_settings);
insert into auth.users (id, email, name, is_instance_admin)
  select load.id('person ' || n), 'person' || n || '@example.com', 'Person ' || n, n = 1 from generate_series(1, 250) n;
insert into auth.sessions (user_id, kind, token_hash, token_expires_at, expires_at)
  select load.id('person ' || n), 'web', sha256(('token-' || n)::bytea), now() + interval '30 days', now() + interval '180 days' from generate_series(1, 250) n;
insert into workspaces (id, name, slug) values (load.id('workspace'), 'Large', 'large');
insert into workspace_counters (workspace_id, last_seq) values (load.id('workspace'), 10 * load.size());
insert into workspace_members (workspace_id, user_id, role)
  select load.id('workspace'), load.id('person ' || n), case when n = 1 then 'owner' when n <= 3 then 'admin' when n <= 203 then 'member' else 'guest' end
  from generate_series(1, 250) n;
insert into task_types (id, workspace_id, name, icon, color, position, is_default)
  select load.id('type ' || n), load.id('workspace'), 'Type ' || n, 'check', 'blue', n, n = 1 from generate_series(1, 4) n;
insert into labels (id, workspace_id, name, color)
  select load.id('label ' || n), load.id('workspace'), 'Label ' || n, 'red' from generate_series(1, 40) n;

-- Project 1 has a fifth of all tasks, projects 2 to 6 have 8% each, and the others share the rest: few have many.
create table load.tasks as
  select n, project, row_number() over (partition by project order by n) as number, now() - interval '3 years' * power(1 - n::float8 / (load.size() + 1), 1.5) as created,
    random() as r, random() as r2, random() as r3
  from (select n, case when n % 10 < 2 then 1 when n % 10 < 6 then 2 + n / 10 % 5 else 7 + floor(54 * power(random(), 2))::int end as project
    from generate_series(1, load.size()) n) t;
insert into projects (id, workspace_id, key, name, visibility, created_by, next_number)
  select load.id('project ' || p), load.id('workspace'), 'P' || chr(65 + p / 26) || chr(65 + p % 26), 'Project ' || p, case when p % 3 = 0 then 'private' else 'workspace' end,
    load.id('person 1'), 1 + coalesce((select max(number) from load.tasks where project = p), 0)
  from generate_series(1, 60) p;
insert into project_members (workspace_id, project_id, user_id, role)
  select distinct on (project, person) load.id('workspace'), load.id('project ' || project), load.id('person ' || person), case when person % 9 = 0 then 'manager' else 'contributor' end
  from (select 1 + (person * 7 + k * 11) % 60 as project, person from generate_series(2, 250) person, generate_series(1, 8) k where person <= 203 or k <= 3
    union select 1, person from generate_series(204, 214) person) m;
insert into statuses (id, workspace_id, project_id, name, category, color, position)
  select load.id('status ' || p || ' ' || n), load.id('workspace'), load.id('project ' || p), (array['Later', 'To do', 'In progress', 'Done', 'Dropped'])[n],
    (array['backlog', 'todo', 'in_progress', 'done', 'cancelled'])[n], 'gray', n
  from generate_series(1, 60) p, generate_series(1, 5) n;

insert into custom_fields (id, workspace_id, name, kind, options)
  select load.id('field ' || kind), load.id('workspace'), 'Field ' || kind, kind, case when kind like '%select' then
    (select jsonb_agg(jsonb_build_object('id', n::text, 'name', 'Option ' || n, 'color', 'blue')) from generate_series(1, 20) n) else '[]' end
  from unnest(array['text', 'number', 'date', 'select', 'multi_select', 'checkbox', 'url', 'person']) kind;
insert into project_fields (workspace_id, project_id, field_id, position)
  select load.id('workspace'), load.id('project ' || p), id, row_number() over (partition by p order by kind) from generate_series(1, 30) p, custom_fields;

-- Old tasks are finished and new ones are not. A third has no description and every tenth has a long one.
insert into tasks (id, workspace_id, project_id, number, type_id, status_id, title, description, priority, assignee_id, due_date, rank, custom, created_by, created_at, updated_at, completed_at, deleted_at)
  select load.at(created), load.id('workspace'), load.id('project ' || project), number, load.id('type ' || 1 + n % 4), load.id('status ' || project || ' ' || status),
    load.words(3 + (r2 * 9)::int), case when r3 < 0.33 then '' when r3 < 0.9 then load.words(10 + (r2 * 60)::int) else load.words(200 + (r2 * 400)::int) end,
    greatest(0, floor(r3 * 8)::int - 3), case when r2 < 0.8 then load.id('person ' || 1 + floor(r3 * 203)::int) end,
    case when r3 < 0.6 then (created + interval '60 days' * r2)::date end, lpad(to_hex((r3 * 4e9)::bigint), 8, '0') || 'V',
    case when project <= 30 and n % 5 > 0 then jsonb_build_object(load.id('field number'), n % 1000, load.id('field date'), created::date + n % 90, load.id('field select'), (1 + n % 20)::text,
      load.id('field multi_select'), jsonb_build_array((1 + n % 7)::text, (8 + n % 11)::text), load.id('field checkbox'), true, load.id('field text'), 'word' || n % 5000,
      load.id('field person'), load.id('person ' || 1 + n % 203)) else '{}' end, load.id('person ' || 1 + n % 203), created, changed,
    case when status >= 4 then changed end, case when n % 97 = 0 then now() - interval '30 days' * r end
  from (select *, case when r < 0.95 - 0.6 * power(n::float8 / load.size(), 8) then case when r2 < 0.9 then 4 else 5 end when r3 < 0.4 then 1 when r3 < 0.8 then 2 else 3 end as status,
      least(now(), created + interval '60 days' * r2 * r2) as changed from load.tasks) t;
create table load.mixed as select id, project_id, created_at, row_number() over (order by random()) as n from tasks;
create unique index on load.mixed (n);
update tasks set parent_id = (select id from tasks p where p.project_id = tasks.project_id and p.number = tasks.number / 10 * 10) where number % 10 between 1 and 3 and number > 10;
insert into task_labels (workspace_id, project_id, task_id, label_id)
  select load.id('workspace'), project_id, id, load.id('label ' || 1 + (n * 3 + k * 7) % 40) from load.mixed, generate_series(1, 2) k where k = 1 or n % 2 = 0;
insert into comments (id, workspace_id, project_id, task_id, author_id, body, created_at)
  select load.at(at), load.id('workspace'), project_id, id, load.id('person ' || 1 + (n * k) % 203), load.words(4 + (n * k % 60)::int), at
  from (select *, least(now(), created_at + k * interval '1 day') as at from load.mixed, generate_series(1, 6) k where k <= 6 * (n % 2)) m;  -- a half has six, the other none
insert into events (workspace_id, seq, created_at, kind, audience, is_audit, project_id, task_id, person_id, actor_id, via, subject_id, subject_version, data)
  select load.id('workspace'), seq, now() - (10 * load.size() + 1 - seq) * interval '90 seconds', case when audit then 'member.updated' else 'task.updated' end,
    case when audit then 'members' else 'project' end, audit, case when not audit then project_id end, case when not audit then id end, case when audit then load.id('person ' || 1 + seq % 250) end,
    load.id('person ' || 1 + seq % 203), 'web', case when not audit then id end, case when not audit then 3 end, case when audit then '{"role": ["guest", "member"]}'::jsonb else '{"changes": {"priority": [1, 2]}}' end
  from (select seq, seq % 50 = 0 as audit, 1 + seq * 7919 % load.size() as n from generate_series(1, 10 * load.size()::bigint) seq) s join load.mixed using (n);
insert into notifications (id, workspace_id, user_id, kind, project_id, task_id, actor_id, event_seq, dedupe_key, created_at, read_at, emailed_at)
  select load.at(at), load.id('workspace'), load.id('person ' || 1 + k % 250), 'commented', project_id, id, load.id('person 1'), k, 'comment ' || k, at, case when k % 50 > 1 then now() end, now()
  from (select k, 1 + k * 31 % load.size() as n, now() - (4 * load.size() + 1 - k) * interval '4 minutes' as at from generate_series(1, 4 * load.size()::bigint) k) s join load.mixed using (n);
-- The newest tenth of them is about a comment, which the inbox quotes.
update events e set kind = 'comment.created', project_id = c.project_id, task_id = c.task_id, subject_id = c.id
  from (select distinct on (n.event_seq) n.event_seq, c.id, c.project_id, c.task_id from notifications n join comments c on c.task_id = n.task_id where n.event_seq > 36 * load.size() / 10 order by n.event_seq, c.id) c
  where e.workspace_id = load.id('workspace') and e.seq = c.event_seq and not e.is_audit;

-- What people do with tasks beside writing: whoever made one or has it watches it, some are linked, some have files.
insert into task_watchers (workspace_id, project_id, task_id, user_id, stopped)
  select workspace_id, project_id, id, created_by, number % 20 = 0 from tasks union select workspace_id, project_id, id, assignee_id, false from tasks where assignee_id <> created_by;
insert into task_links (workspace_id, from_project_id, from_task_id, to_project_id, to_task_id, kind, created_by)
  select load.id('workspace'), a.project_id, a.id, b.project_id, b.id, (array['blocks', 'relates', 'blocks', 'duplicates'])[1 + a.n % 4], load.id('person 2')
  from load.mixed a join load.mixed b on b.n = a.n + load.size() / 2 where a.n % 4 = 0;
insert into files (workspace_id, project_id, task_id, uploaded_by, name, content_type, size_bytes, sha256, storage_key)
  select load.id('workspace'), project_id, id, load.id('person ' || 1 + n % 203), 'file ' || k || '.pdf', 'application/pdf', 100000, sha256((n || ' ' || k)::text::bytea), 'none/' || n || '/' || k
  from load.mixed, generate_series(1, 3) k where n % 5 = 0;
insert into views (workspace_id, project_id, owner_id, name, layout, query, shared)
  select load.id('workspace'), case when n % 4 > 0 then load.id('project ' || 1 + n % 60) end, load.id('person ' || 1 + n % 203), 'View ' || n, 'list',
    '{"filter": [{"field": "priority", "op": "in", "values": [3, 4]}], "sort": [{"field": "due_date", "direction": "asc"}], "columns": []}', n % 3 = 0
  from generate_series(1, 600) n;
