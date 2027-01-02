-- What people do with their imports. The rest runs in the background, see further below.

-- name: AddImport :one
insert into imports (workspace_id, source, created_by) values (app.workspace_id(), @source, app.user_id()) returning id;

-- name: Imports :many
select id, source, state, file_name, is_trial, total, done, result, problem, created_by, created_at, finished_at from imports order by id desc limit 50;

-- name: ShowImport :one
select id, source, state, file_name, content_key, is_trial, options, mapping, found, result, problem, total, done, failed, created_by, created_at, finished_at, has_secret
from imports where id = @id;

-- The lock lets two changes of one import happen one after another.
-- name: LockImport :one
select state, run from imports where id = @id for update;

-- name: SetImportContent :exec
update imports set content_key = @key, file_name = @name, state = 'draft', problem = null, beat_at = now() where id = @id;

-- name: SetImportSecret :exec
update imports set credentials_sealed = @sealed, beat_at = now() where id = @id;

-- name: ConfigureImport :exec
update imports set options = @options, mapping = @mapping, found = @found, state = @state, problem = null where id = @id;

-- name: BeginImport :one
update imports set state = 'running', is_trial = @is_trial, beat_at = null, total = null, done = 0, failed = 0, result = '{}', problem = null, run = run + 1, stalls = 0 where id = @id returning run;

-- name: CancelImport :execrows
update imports set state = 'cancelled', beat_at = now() where id = @id and state = 'running';

-- name: ForgetImportSecret :exec
update imports set credentials_sealed = null where id = @id;

-- name: ImportProblems :many
select kind, source_id, problem::text as problem from import_items
where import_id = @import and problem is not null and (kind, source_id) > (@after_kind::text, @after_id::text) order by kind, source_id limit @most;

-- Everybody who can get a task, with the mail address by which the source may know them.
-- name: PeopleForImport :many
select id, name, coalesce(email, '')::text as email, (role <> 'guest')::bool as is_full from people where removed_at is null order by id;

-- name: WhoSeesProject :many
select pe.id from projects p cross join people pe left join project_members pm on pm.project_id = p.id and pm.user_id = pe.id
where p.id = @project and pe.removed_at is null and (pm.user_id is not null or p.visibility = 'workspace' and pe.role <> 'guest');

-- From here on it is the job that asks, with the rights of taskpro_worker. It says who acts with ActAs, and every
-- statement names the workspace, because no rule of the database does it for this role.

-- name: ImportToRun :one
select id, workspace_id, source, state, run, is_trial, options, mapping, found, content_key, credentials_sealed, done, result, created_by as person from imports where id = @id;

-- A run that was stopped goes on. The first one that comes here after five minutes of silence takes it. Until its job begins it may wait as long as it must.
-- name: StalledImports :many
update imports set beat_at = case when stalls >= 5 then beat_at end, stalls = stalls + 1 where id in (
  select i.id from imports i where i.state = 'running' and i.beat_at < now() - interval '5 minutes' for update skip locked)
returning id, run, stalls;

-- name: BeatImport :execrows
update imports set beat_at = now() where id = @id and state = 'running' and run = @run;

-- Only the projects are new. The stored people stay, because somebody in the list of the run may have deleted their account.
-- name: SaveMapping :exec
update imports set mapping = jsonb_set(@mapping::jsonb, '{people}', coalesce(mapping->'people', '[]')) where id = @id;

-- Without those who have deleted their account since the run began, see app.forget_person.
-- name: SaveFound :exec
update imports set options = @options, found = @found, mapping = jsonb_set(@mapping::jsonb, '{people}', coalesce((
  select jsonb_agg(p.one order by p.place) from jsonb_array_elements(@mapping::jsonb->'people') with ordinality p (one, place)
  where not exists (select 1 from auth.users u where u.id = (p.one->>'user_id')::uuid and u.deleted_at is not null)), '[]')) where imports.id = @id;

-- name: CountImport :exec
update imports set total = @total where id = @id;

-- A run that was stopped passes first what is done already, and that is no progress. One that is behind another run of the same import takes nothing back.
-- name: ProgressImport :exec
update imports set done = greatest(done, @done::int), failed = case when @done::int >= done then @failed else failed end, result = case when @done::int >= done then @result else result end,
  beat_at = now(), stalls = case when @done::int > done then 0 else stalls end where id = @id and state = 'running';

-- After a trial run the token is still needed.
-- name: EndImport :execrows
update imports set state = @state, problem = sqlc.narg(problem), finished_at = now(),
  credentials_sealed = case when is_trial then credentials_sealed end
where id = @id and state = 'running' and run = @run;

-- name: ForgetProblems :exec
with gone as (delete from import_items d where d.import_id = @import and d.target_id is null)
update import_items i set problem = null where i.import_id = @import and i.target_id is not null and i.problem is not null;

-- name: ImportItems :many
select source_id, target_id, version, stamp from import_items where import_id = @import and kind = @kind and source_id = any(@ids::text[]);

-- name: NoteItems :exec
insert into import_items (import_id, workspace_id, kind, source_id, target_id, problem, version, stamp)
select @import, app.workspace_id(), r.kind, r.source_id, r.target_id, r.problem, r.version, r.stamp
from jsonb_to_recordset(@items::jsonb) as r (kind text, source_id text, target_id uuid, problem text, version int, stamp text)
on conflict (import_id, kind, source_id) do update set target_id = coalesce(excluded.target_id, import_items.target_id), problem = excluded.problem,
  version = coalesce(excluded.version, import_items.version), stamp = case when @is_trial::bool then import_items.stamp else excluded.stamp end;

-- name: TasksForImport :many
select t.id, t.project_id, t.version, t.deleted_at, t.type_id, t.status_id, t.parent_id, t.title, t.description, t.priority, t.assignee_id, t.start_date, t.due_date, t.custom,
  array(select l.label_id from task_labels l where l.task_id = t.id order by l.label_id)::uuid[] as labels
from tasks t where t.workspace_id = app.workspace_id() and t.id = any(@ids::uuid[]) for no key update of t;

-- Also of a project that the person cannot see, as with the rule that keeps keys apart.
-- name: KeyTaken :one
select exists (select from projects where workspace_id = app.workspace_id() and key = @key);

-- name: KeysThere :many
select key from projects where workspace_id = app.workspace_id() and key = any(@keys::text[]);

-- name: NumbersTaken :many
select number from tasks where project_id = @project and number = any(@numbers::int[]);

-- name: RaiseTaskNumber :exec
update projects set next_number = greatest(next_number, @next::int) where id = @project and workspace_id = app.workspace_id();

-- name: AddImportedTasks :exec
insert into tasks (id, workspace_id, project_id, number, type_id, status_id, parent_id, title, description, priority, assignee_id, start_date, due_date, rank, custom,
  external_author, created_by, created_at, updated_at, completed_at)
select r.id, app.workspace_id(), r.project_id, r.number, r.type_id, r.status_id, r.parent_id, r.title, r.description, r.priority, r.assignee_id, r.start_date, r.due_date, r.rank, r.custom,
  r.external_author, coalesce(r.author, app.user_id()), coalesce(r.created_at, now()), coalesce(r.updated_at, r.created_at, now()), r.completed_at
from jsonb_to_recordset(@tasks::jsonb) as r (id uuid, project_id uuid, number int, type_id uuid, status_id uuid, parent_id uuid, title text, description text, priority smallint,
  assignee_id uuid, start_date date, due_date date, rank text, custom jsonb, external_author text, author uuid, created_at timestamptz, updated_at timestamptz, completed_at timestamptz);

-- name: ChangeImportedTask :one
update tasks set type_id = @type, status_id = @status, parent_id = @parent, title = @title, description = @description, priority = @priority,
  assignee_id = @assignee, start_date = @start_date, due_date = @due_date, custom = @custom, completed_at = coalesce(sqlc.narg(completed_at), completed_at)
where id = @id and workspace_id = app.workspace_id() returning version;

-- name: DropLabelsOfImported :exec
delete from task_labels where task_id = any(@tasks::uuid[]) and workspace_id = app.workspace_id();

-- name: LabelImported :exec
insert into task_labels (workspace_id, project_id, task_id, label_id)
select app.workspace_id(), t.project_id, t.id, r.label from (select unnest(@tasks::uuid[]) as task, unnest(@labels::uuid[]) as label) r join tasks t on t.id = r.task and t.workspace_id = app.workspace_id()
on conflict do nothing;

-- name: WatchImported :exec
insert into task_watchers (workspace_id, project_id, task_id, user_id)
select app.workspace_id(), t.project_id, t.id, r.person from (select unnest(@tasks::uuid[]) as task, unnest(@people::uuid[]) as person) r join tasks t on t.id = r.task and t.workspace_id = app.workspace_id()
on conflict do nothing;

-- name: AddImportedComments :exec
insert into comments (id, workspace_id, project_id, task_id, author_id, external_author, body, created_at, edited_at)
select r.id, app.workspace_id(), t.project_id, t.id, coalesce(r.author, app.user_id()), r.external_author, r.body, coalesce(r.created_at, now()), r.edited_at
from jsonb_to_recordset(@comments::jsonb) as r (id uuid, task_id uuid, author uuid, external_author text, body text, created_at timestamptz, edited_at timestamptz)
join tasks t on t.id = r.task_id and t.workspace_id = app.workspace_id() and t.deleted_at is null;

-- name: AddImportedFile :execrows
insert into files (id, workspace_id, project_id, task_id, comment_id, uploaded_by, name, content_type, size_bytes, sha256, storage_key, width, height, turning, created_at)
select @id, app.workspace_id(), t.project_id, t.id, sqlc.narg(comment), coalesce(sqlc.narg(author)::uuid, app.user_id()), @name, @content_type, @size_bytes, @sha256, @storage_key, sqlc.narg(width), sqlc.narg(height), @turning,
  coalesce(sqlc.narg(created_at)::pg_catalog.timestamptz, now())
from tasks t where t.id = @task and t.workspace_id = app.workspace_id() and t.deleted_at is null;

-- name: LinkImported :execrows
insert into task_links (workspace_id, from_project_id, from_task_id, to_project_id, to_task_id, kind, created_by)
select app.workspace_id(), f.project_id, f.id, t.project_id, t.id, @kind, app.user_id() from tasks f, tasks t
where f.id = @from_task and t.id = @to_task and f.id <> t.id and f.workspace_id = app.workspace_id() and t.workspace_id = app.workspace_id()
on conflict do nothing;

-- The file is needed as long as somebody may start the import again, and the token until then.
-- name: ForgetImportContents :execrows
update imports set content_key = null, credentials_sealed = null where id in (
  select i.id from imports i where (i.content_key is not null or i.credentials_sealed is not null) and i.state <> 'running'
    and greatest(i.beat_at, i.finished_at, i.created_at) < sqlc.arg(now)::pg_catalog.timestamptz - interval '30 days' limit 1000);
