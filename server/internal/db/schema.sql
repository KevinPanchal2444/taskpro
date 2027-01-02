-- Made from the migrations by `go run ./tools/dev gen`. Do not edit.
--
-- PostgreSQL database dump
--

\restrict schema


SET statement_timeout = 0;
SET lock_timeout = 0;
SET idle_in_transaction_session_timeout = 0;
SET transaction_timeout = 0;
SET client_encoding = 'UTF8';
SET standard_conforming_strings = on;
SELECT pg_catalog.set_config('search_path', '', false);
SET check_function_bodies = false;
SET xmloption = content;
SET client_min_messages = warning;
SET row_security = off;

--
-- Name: app; Type: SCHEMA; Schema: -; Owner: taskpro_owner
--

CREATE SCHEMA app;


ALTER SCHEMA app OWNER TO taskpro_owner;

--
-- Name: auth; Type: SCHEMA; Schema: -; Owner: taskpro_owner
--

CREATE SCHEMA auth;


ALTER SCHEMA auth OWNER TO taskpro_owner;

--
-- Name: river; Type: SCHEMA; Schema: -; Owner: taskpro_owner
--

CREATE SCHEMA river;


ALTER SCHEMA river OWNER TO taskpro_owner;

--
-- Name: river_job_state; Type: TYPE; Schema: river; Owner: taskpro_owner
--

CREATE TYPE river.river_job_state AS ENUM (
    'available',
    'cancelled',
    'completed',
    'discarded',
    'pending',
    'retryable',
    'running',
    'scheduled'
);


ALTER TYPE river.river_job_state OWNER TO taskpro_owner;

--
-- Name: audit_address(bigint); Type: FUNCTION; Schema: app; Owner: taskpro_owner
--

CREATE FUNCTION app.audit_address(entry bigint) RETURNS text
    LANGUAGE sql STABLE SECURITY DEFINER
    SET search_path TO ''
    AS $$
    select coalesce((select host(e.ip) from public.events e
      where (select app.can('audit.read')) and e.workspace_id = (select app.workspace_id()) and e.seq = entry and e.is_audit), '')
  $$;


ALTER FUNCTION app.audit_address(entry bigint) OWNER TO taskpro_owner;

--
-- Name: can(text); Type: FUNCTION; Schema: app; Owner: taskpro_owner
--

CREATE FUNCTION app.can(permission text) RETURNS boolean
    LANGUAGE sql STABLE
    SET search_path TO ''
    AS $$ select permission = any (app.my_permissions()) $$;


ALTER FUNCTION app.can(permission text) OWNER TO taskpro_owner;

--
-- Name: category_changed(); Type: FUNCTION; Schema: app; Owner: taskpro_owner
--

CREATE FUNCTION app.category_changed() RETURNS trigger
    LANGUAGE plpgsql SECURITY DEFINER
    SET search_path TO ''
    AS $$
  declare finished boolean := new.category in ('done', 'cancelled');
  begin
    perform set_config('app.not_an_edit', 'on', true);
    update public.tasks set completed_at = case when finished then now() end
      where project_id = new.project_id and status_id = new.id and (completed_at is not null) <> finished;
    perform set_config('app.not_an_edit', 'off', true);
    return null;
  end $$;


ALTER FUNCTION app.category_changed() OWNER TO taskpro_owner;

--
-- Name: comment_edited(); Type: FUNCTION; Schema: app; Owner: taskpro_owner
--

CREATE FUNCTION app.comment_edited() RETURNS trigger
    LANGUAGE plpgsql
    SET search_path TO ''
    AS $$ begin new.edited_at := now(); return new; end $$;


ALTER FUNCTION app.comment_edited() OWNER TO taskpro_owner;

--
-- Name: create_project(text, text, text, text, text[]); Type: FUNCTION; Schema: app; Owner: taskpro_owner
--

CREATE FUNCTION app.create_project(new_key text, new_name text, new_visibility text, new_default_role text, status_names text[]) RETURNS uuid
    LANGUAGE plpgsql SECURITY DEFINER
    SET search_path TO ''
    AS $$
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


ALTER FUNCTION app.create_project(new_key text, new_name text, new_visibility text, new_default_role text, status_names text[]) OWNER TO taskpro_owner;

--
-- Name: create_workspace(text, text, text[]); Type: FUNCTION; Schema: app; Owner: taskpro_owner
--

CREATE FUNCTION app.create_workspace(new_name text, new_slug text, type_names text[]) RETURNS uuid
    LANGUAGE plpgsql SECURITY DEFINER
    SET search_path TO ''
    AS $$
  declare new_id uuid;
  begin
    perform 1 from auth.users u where u.id = (select app.user_id()) and u.deleted_at is null for share;
    if not found or not app.may_create_workspace() then
      raise exception 'not allowed to create a workspace' using errcode = '42501';
    end if;
    insert into public.workspaces (name, slug) values (new_name, new_slug) returning id into new_id;
    insert into public.workspace_counters (workspace_id) values (new_id);
    insert into public.workspace_members (workspace_id, user_id, role) values (new_id, app.user_id(), 'owner');
    insert into public.task_types (workspace_id, name, icon, color, position, is_default)
      values (new_id, type_names[1], 'check', 'blue', 1, true), (new_id, type_names[2], 'bug', 'red', 2, false);
    return new_id;
  end $$;


ALTER FUNCTION app.create_workspace(new_name text, new_slug text, type_names text[]) OWNER TO taskpro_owner;

--
-- Name: data_to_show(uuid, jsonb); Type: FUNCTION; Schema: app; Owner: taskpro_owner
--

CREATE FUNCTION app.data_to_show(project uuid, data jsonb) RETURNS jsonb
    LANGUAGE sql STABLE
    SET search_path TO ''
    AS $$
    select case when project is null or data #> '{changes,name}' is null and not data ? 'key' then data
                when exists (select 1 from public.projects p where p.id = project) or app.can('projects.join') then data
                else (data #- '{changes,name}') - 'key' end
  $$;


ALTER FUNCTION app.data_to_show(project uuid, data jsonb) OWNER TO taskpro_owner;

--
-- Name: deleted_projects(); Type: FUNCTION; Schema: app; Owner: taskpro_owner
--

CREATE FUNCTION app.deleted_projects() RETURNS uuid[]
    LANGUAGE sql STABLE SECURITY DEFINER
    SET search_path TO ''
    AS $$ select coalesce(array_agg(a.project_id), '{}') from app.project_access() a where a.deleted and 'project.delete' = any (a.permissions) $$;


ALTER FUNCTION app.deleted_projects() OWNER TO taskpro_owner;

--
-- Name: deletion_time(); Type: FUNCTION; Schema: app; Owner: taskpro_owner
--

CREATE FUNCTION app.deletion_time() RETURNS trigger
    LANGUAGE plpgsql
    SET search_path TO ''
    AS $$
  declare
    days constant int := case tg_table_name when 'files' then 7 else 30 end;
  begin
    if new.deleted_at is not null then
      new.deleted_at := coalesce(old.deleted_at, now());
    elsif old.deleted_at < clock_timestamp() - make_interval(days => days) then
      raise exception 'this was deleted more than % days ago and cannot be restored', days using errcode = '42501';
    end if;
    if tg_table_name = 'tasks' then
      new.deleted_by := case when new.deleted_at is null then null when old.deleted_at is null then app.user_id() else old.deleted_by end;
    end if;
    return new;
  end $$;


ALTER FUNCTION app.deletion_time() OWNER TO taskpro_owner;

--
-- Name: fixed_role(text); Type: FUNCTION; Schema: app; Owner: taskpro_owner
--

CREATE FUNCTION app.fixed_role(role text) RETURNS text[]
    LANGUAGE sql IMMUTABLE
    RETURN CASE role WHEN 'owner'::text THEN ARRAY['workspace.read'::text, 'members.read'::text, 'views.own'::text, 'labels.create'::text, 'projects.create'::text, 'labels.manage'::text, 'types.manage'::text, 'fields.manage'::text, 'invitations.manage'::text, 'members.manage'::text, 'roles.manage'::text, 'projects.manage_open'::text, 'projects.join'::text, 'imports.run'::text, 'workspace.export'::text, 'webhooks.manage'::text, 'audit.read'::text, 'workspace.manage'::text, 'owners.manage'::text, 'workspace.delete'::text] WHEN 'admin'::text THEN ARRAY['workspace.read'::text, 'members.read'::text, 'views.own'::text, 'labels.create'::text, 'projects.create'::text, 'labels.manage'::text, 'types.manage'::text, 'fields.manage'::text, 'invitations.manage'::text, 'members.manage'::text, 'roles.manage'::text, 'projects.manage_open'::text, 'projects.join'::text, 'imports.run'::text, 'workspace.export'::text, 'webhooks.manage'::text, 'audit.read'::text, 'workspace.manage'::text] WHEN 'member'::text THEN ARRAY['workspace.read'::text, 'members.read'::text, 'views.own'::text, 'labels.create'::text] WHEN 'guest'::text THEN ARRAY['workspace.read'::text, 'views.own'::text] WHEN 'manager'::text THEN ARRAY['project.read'::text, 'comments.write'::text, 'files.write'::text, 'tasks.create'::text, 'tasks.edit'::text, 'tasks.delete'::text, 'comments.moderate'::text, 'tasks.purge'::text, 'project.export'::text, 'project.members'::text, 'project.manage'::text, 'project.delete'::text] WHEN 'contributor'::text THEN ARRAY['project.read'::text, 'comments.write'::text, 'files.write'::text, 'tasks.create'::text, 'tasks.edit'::text, 'tasks.delete'::text] WHEN 'commenter'::text THEN ARRAY['project.read'::text, 'comments.write'::text, 'files.write'::text] WHEN 'viewer'::text THEN ARRAY['project.read'::text] ELSE '{}'::text[] END;


ALTER FUNCTION app.fixed_role(role text) OWNER TO taskpro_owner;

--
-- Name: forget_comment(); Type: FUNCTION; Schema: app; Owner: taskpro_owner
--

CREATE FUNCTION app.forget_comment() RETURNS trigger
    LANGUAGE plpgsql SECURITY DEFINER
    SET search_path TO ''
    AS $$
  begin
    update public.idempotency_keys set response_body = jsonb_set(response_body, '{Body,body}', '""')
      where user_id = old.author_id and response_body #>> '{Body,id}' = old.id::text;
    return null;
  end $$;


ALTER FUNCTION app.forget_comment() OWNER TO taskpro_owner;

--
-- Name: forget_person(uuid, timestamp with time zone); Type: FUNCTION; Schema: app; Owner: taskpro_owner
--

CREATE FUNCTION app.forget_person(person uuid, at timestamp with time zone) RETURNS void
    LANGUAGE plpgsql SECURITY DEFINER
    SET search_path TO ''
    AS $$
  declare address text;
  begin
    select u.email into strict address from auth.users u where u.id = person for update;
    delete from auth.devices where user_id = person;
    delete from auth.sessions where user_id = person;           -- and with them the tokens of apps
    delete from auth.auth_codes where user_id = person;
    delete from auth.email_tokens where user_id = person;
    delete from auth.totp where user_id = person;
    delete from auth.recovery_codes where user_id = person;
    delete from auth.user_identities where user_id = person;
    delete from auth.api_tokens where user_id = person;
    delete from public.invitations where email = address or accepted_by = person;
    delete from public.notifications where user_id = person;
    delete from public.notification_settings where user_id = person;
    delete from public.task_watchers where user_id = person;
    delete from public.idempotency_keys where user_id = person;
    delete from public.views where owner_id = person and not shared;
    update public.imports set credentials_sealed = null where created_by = person and credentials_sealed is not null;
    update public.imports set mapping = jsonb_set(mapping, '{people}', coalesce((select jsonb_agg(p.one order by p.place)
        from jsonb_array_elements(mapping->'people') with ordinality p (one, place) where p.one->>'user_id' is distinct from person::text), '[]'))
      where mapping @> jsonb_build_object('people', jsonb_build_array(jsonb_build_object('user_id', person)));
    delete from public.exports where user_id = person and state in ('waiting', 'running');
    update public.exports set expires_at = at where user_id = person;      -- the cleaning of the night also deletes the file
    update auth.users set name = 'Deleted person', email = person || '@deleted.invalid', password_hash = null, locale = 'en', timezone = 'UTC',
      avatar_key = null, avatar_sha256 = null, is_instance_admin = false, updated_at = at, deactivated_at = coalesce(deactivated_at, at), deleted_at = at
      where id = person;
  end $$;


ALTER FUNCTION app.forget_person(person uuid, at timestamp with time zone) OWNER TO taskpro_owner;

--
-- Name: forget_task(); Type: FUNCTION; Schema: app; Owner: taskpro_owner
--

CREATE FUNCTION app.forget_task() RETURNS trigger
    LANGUAGE plpgsql SECURITY DEFINER
    SET search_path TO ''
    AS $$
  begin
    update public.idempotency_keys set response_body = jsonb_set(jsonb_set(response_body, '{Body,title}', '""'), '{Body,description}', '""')
      where user_id = old.created_by and response_body #>> '{Body,id}' = old.id::text;
    return null;
  end $$;


ALTER FUNCTION app.forget_task() OWNER TO taskpro_owner;

--
-- Name: give_role_back(); Type: FUNCTION; Schema: app; Owner: taskpro_owner
--

CREATE FUNCTION app.give_role_back() RETURNS trigger
    LANGUAGE plpgsql
    SET search_path TO ''
    AS $$ begin new.role_id := null; return new; end $$;


ALTER FUNCTION app.give_role_back() OWNER TO taskpro_owner;

--
-- Name: guard_archived(); Type: FUNCTION; Schema: app; Owner: taskpro_owner
--

CREATE FUNCTION app.guard_archived() RETURNS trigger
    LANGUAGE plpgsql
    SET search_path TO ''
    AS $$
  declare was jsonb := to_jsonb(old) - 'updated_at'; becomes jsonb := to_jsonb(new) - 'updated_at';
  begin
    if current_user <> 'taskpro_app' or new.archived_at is null and was - 'archived_at' = becomes - 'archived_at'
       or new.deleted_at is distinct from old.deleted_at and was - 'deleted_at' = becomes - 'deleted_at' then
      return new;
    end if;
    raise exception 'an archived project cannot be changed' using errcode = '42501';
  end $$;


ALTER FUNCTION app.guard_archived() OWNER TO taskpro_owner;

--
-- Name: guard_change(); Type: FUNCTION; Schema: app; Owner: taskpro_owner
--

CREATE FUNCTION app.guard_change() RETURNS trigger
    LANGUAGE plpgsql
    SET search_path TO ''
    AS $$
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
                           and case when new.visibility is distinct from old.visibility then app.fixed_role('manager') <@ a.permissions
                                    when new.visibility = 'private' then true
                                    else app.fixed_role(new.default_role) <@ a.permissions and app.fixed_role(old.default_role) <@ a.permissions end);
    elsif tg_table_name = 'projects' then
      allowed := new.id = any (app.projects_with(tg_argv[0], true));
    else
      allowed := new.project_id = any (app.projects_with(tg_argv[0]))
        and (tg_argv[0] = 'tasks.create' or old.project_id = any (app.projects_with(tg_argv[0])));   -- moved and binned at once
    end if;
    if not allowed then raise exception 'needs %', tg_argv[0] using errcode = '42501'; end if;
    return new;
  end $$;


ALTER FUNCTION app.guard_change() OWNER TO taskpro_owner;

--
-- Name: guard_role(); Type: FUNCTION; Schema: app; Owner: taskpro_owner
--

CREATE FUNCTION app.guard_role() RETURNS trigger
    LANGUAGE plpgsql
    SET search_path TO ''
    AS $$
  begin
    if current_user = 'taskpro_app' then
      if not app.may_grow(new.id, new.permissions) then
        raise exception 'this role would give the person more than they have in a project' using errcode = '42501', constraint = 'role_held';
      end if;
    end if;
    return new;
  end $$;


ALTER FUNCTION app.guard_role() OWNER TO taskpro_owner;

--
-- Name: guard_tasks(); Type: FUNCTION; Schema: app; Owner: taskpro_owner
--

CREATE FUNCTION app.guard_tasks() RETURNS trigger
    LANGUAGE plpgsql
    SET search_path TO ''
    AS $$
  begin
    if current_user <> 'taskpro_app' then return null; end if;
    if exists (
      select 1 from (select id, project_id, deleted_at from was union all select id, project_id, deleted_at from becomes) both_sides
      group by id having (count(deleted_at) = 1 or min(deleted_at) <> max(deleted_at))
        and bool_or(project_id <> all ((select app.projects_with('tasks.delete'))::uuid[]))) then     -- moved and binned at once
      raise exception 'needs tasks.delete' using errcode = '42501';
    end if;
    if exists (
      select 1 from (select id, project_id, false as is_new from was union all select id, project_id, true from becomes) both_sides
      group by id having count(distinct project_id) > 1
        and bool_or(is_new and project_id <> all ((select app.projects_with('tasks.create'))::uuid[]))) then
      raise exception 'needs tasks.create' using errcode = '42501';
    end if;
    return null;
  end $$;


ALTER FUNCTION app.guard_tasks() OWNER TO taskpro_owner;

--
-- Name: has_webhooks(uuid); Type: FUNCTION; Schema: app; Owner: taskpro_owner
--

CREATE FUNCTION app.has_webhooks(workspace uuid) RETURNS boolean
    LANGUAGE sql STABLE SECURITY DEFINER
    SET search_path TO ''
    AS $$ select exists (select 1 from public.webhooks w where w.workspace_id = workspace and w.enabled) $$;


ALTER FUNCTION app.has_webhooks(workspace uuid) OWNER TO taskpro_owner;

--
-- Name: invitations_by_role(uuid); Type: FUNCTION; Schema: app; Owner: taskpro_owner
--

CREATE FUNCTION app.invitations_by_role(wanted uuid) RETURNS uuid[]
    LANGUAGE sql STABLE SECURITY DEFINER
    SET search_path TO ''
    AS $$
    select coalesce(array_agg(i.id order by i.id), '{}') from public.invitations i
    where (select app.may_change_roles(r.scope) from public.roles r where r.id = wanted and r.workspace_id = (select app.workspace_id()))
      and i.workspace_id = (select app.workspace_id()) and i.accepted_at is null and i.cancelled_at is null
      and (exists (select 1 from public.workspace_members m where m.workspace_id = i.workspace_id and m.user_id = i.invited_by and m.role_id = wanted)
           or exists (select 1 from public.project_members pm where pm.project_id = i.project_id and pm.user_id = i.invited_by and pm.role_id = wanted))
  $$;


ALTER FUNCTION app.invitations_by_role(wanted uuid) OWNER TO taskpro_owner;

--
-- Name: is_full_member(); Type: FUNCTION; Schema: app; Owner: taskpro_owner
--

CREATE FUNCTION app.is_full_member() RETURNS boolean
    LANGUAGE sql STABLE SECURITY DEFINER
    SET search_path TO ''
    AS $$
    select exists (select 1 from public.workspace_members m
                   where m.workspace_id = (select app.workspace_id()) and m.user_id = (select app.user_id())
                     and m.removed_at is null and m.role <> 'guest')
  $$;


ALTER FUNCTION app.is_full_member() OWNER TO taskpro_owner;

--
-- Name: is_member(uuid); Type: FUNCTION; Schema: app; Owner: taskpro_owner
--

CREATE FUNCTION app.is_member(person uuid) RETURNS boolean
    LANGUAGE sql STABLE SECURITY DEFINER
    SET search_path TO ''
    AS $$
    select exists (select 1 from public.workspace_members m
                   where m.workspace_id = (select app.workspace_id()) and m.user_id = person and m.removed_at is null)
  $$;


ALTER FUNCTION app.is_member(person uuid) OWNER TO taskpro_owner;

--
-- Name: join_project(uuid); Type: FUNCTION; Schema: app; Owner: taskpro_owner
--

CREATE FUNCTION app.join_project(target uuid) RETURNS void
    LANGUAGE plpgsql SECURITY DEFINER
    SET search_path TO ''
    AS $$
  begin
    if not app.can('projects.join') then
      raise exception 'not allowed to join' using errcode = '42501';
    end if;
    insert into public.project_members (workspace_id, project_id, user_id, role)
      select p.workspace_id, p.id, app.user_id(), 'manager'
      from public.projects p where p.id = target and p.workspace_id = (select app.workspace_id()) and p.visibility = 'private' and p.deleted_at is null
      on conflict (project_id, user_id) do update set role = 'manager', role_id = null;
  end $$;


ALTER FUNCTION app.join_project(target uuid) OWNER TO taskpro_owner;

--
-- Name: known_people(); Type: FUNCTION; Schema: app; Owner: taskpro_owner
--

CREATE FUNCTION app.known_people() RETURNS uuid[]
    LANGUAGE sql STABLE SECURITY DEFINER
    SET search_path TO ''
    AS $$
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


ALTER FUNCTION app.known_people() OWNER TO taskpro_owner;

--
-- Name: leave_workspace(); Type: FUNCTION; Schema: app; Owner: taskpro_owner
--

CREATE FUNCTION app.leave_workspace() RETURNS void
    LANGUAGE sql SECURITY DEFINER
    SET search_path TO ''
    AS $$
    update public.workspace_members set removed_at = now()
    where workspace_id = (select app.workspace_id()) and user_id = (select app.user_id())
  $$;


ALTER FUNCTION app.leave_workspace() OWNER TO taskpro_owner;

--
-- Name: mail_wanted(jsonb, text); Type: FUNCTION; Schema: app; Owner: taskpro_owner
--

CREATE FUNCTION app.mail_wanted(settings jsonb, kind text) RETURNS boolean
    LANGUAGE sql IMMUTABLE
    SET search_path TO ''
    AS $$
  select coalesce((settings -> 'mail' ->> case when kind in ('due_soon', 'overdue') then 'reminders' else kind end)::boolean, kind <> 'status_changed')
$$;


ALTER FUNCTION app.mail_wanted(settings jsonb, kind text) OWNER TO taskpro_owner;

--
-- Name: may_change_roles(text); Type: FUNCTION; Schema: app; Owner: taskpro_owner
--

CREATE FUNCTION app.may_change_roles(kind text) RETURNS boolean
    LANGUAGE sql STABLE
    SET search_path TO ''
    AS $$ select app.can('roles.manage') and (kind = 'workspace' or app.can('projects.manage_open') and app.can('projects.join')) $$;


ALTER FUNCTION app.may_change_roles(kind text) OWNER TO taskpro_owner;

--
-- Name: may_create_workspace(); Type: FUNCTION; Schema: app; Owner: taskpro_owner
--

CREATE FUNCTION app.may_create_workspace() RETURNS boolean
    LANGUAGE sql STABLE SECURITY DEFINER
    SET search_path TO ''
    AS $$
    select exists (
      select 1 from auth.users u, auth.instance_settings s
      where u.id = (select app.user_id()) and u.deactivated_at is null
        and (u.is_instance_admin or s.who_creates_workspaces = 'everyone')
    )
  $$;


ALTER FUNCTION app.may_create_workspace() OWNER TO taskpro_owner;

--
-- Name: may_give(text, uuid); Type: FUNCTION; Schema: app; Owner: taskpro_owner
--

CREATE FUNCTION app.may_give(role text, role_id uuid) RETURNS boolean
    LANGUAGE sql STABLE SECURITY DEFINER
    SET search_path TO ''
    AS $$
    select case when role_id is null and role in ('member', 'guest') then true
                when role_id is null then app.fixed_role(role) <@ app.my_permissions()
                else exists (select 1 from public.roles r
                             where r.id = may_give.role_id and r.workspace_id = (select app.workspace_id())
                               and r.scope = 'workspace' and r.permissions <@ app.my_permissions()) end
  $$;


ALTER FUNCTION app.may_give(role text, role_id uuid) OWNER TO taskpro_owner;

--
-- Name: may_give_in(uuid, text, uuid); Type: FUNCTION; Schema: app; Owner: taskpro_owner
--

CREATE FUNCTION app.may_give_in(project uuid, role text, role_id uuid) RETURNS boolean
    LANGUAGE sql STABLE SECURITY DEFINER
    SET search_path TO ''
    AS $$
    select exists (
      select 1 from app.project_access() a
      where a.project_id = project and 'project.members' = any (a.permissions) and not a.archived and not a.deleted
        and case when role_id is null then app.fixed_role(role) <@ a.permissions
                 else exists (select 1 from public.roles r
                              where r.id = may_give_in.role_id and r.workspace_id = (select app.workspace_id())
                                and r.scope = 'project' and r.permissions <@ a.permissions) end)
  $$;


ALTER FUNCTION app.may_give_in(project uuid, role text, role_id uuid) OWNER TO taskpro_owner;

--
-- Name: may_grow(uuid, text[]); Type: FUNCTION; Schema: app; Owner: taskpro_owner
--

CREATE FUNCTION app.may_grow(wanted uuid, allows text[]) RETURNS boolean
    LANGUAGE sql STABLE SECURITY DEFINER
    SET search_path TO ''
    AS $$
    select not exists (select 1 from public.project_members pm left join app.project_access() a on a.project_id = pm.project_id
      where pm.workspace_id = (select app.workspace_id()) and pm.user_id = (select app.user_id()) and pm.role_id = wanted
        and not coalesce(allows <@ a.permissions, false))
  $$;


ALTER FUNCTION app.may_grow(wanted uuid, allows text[]) OWNER TO taskpro_owner;

--
-- Name: member_after_change(); Type: FUNCTION; Schema: app; Owner: taskpro_owner
--

CREATE FUNCTION app.member_after_change() RETURNS trigger
    LANGUAGE plpgsql SECURITY DEFINER
    SET search_path TO ''
    AS $$
  begin
    if old.role = 'owner' and old.removed_at is null and (new.role <> 'owner' or new.removed_at is not null) then
      perform 1 from public.workspaces w where w.id = new.workspace_id for no key update;   -- two owners cannot leave at once
      if not exists (select 1 from public.workspace_members m join auth.users u on u.id = m.user_id
                     where m.workspace_id = new.workspace_id and m.role = 'owner' and m.removed_at is null
                       and u.deactivated_at is null and u.deleted_at is null)
         and exists (select 1 from public.workspaces w where w.id = new.workspace_id and w.deleted_at is null) then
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


ALTER FUNCTION app.member_after_change() OWNER TO taskpro_owner;

--
-- Name: my_permissions(); Type: FUNCTION; Schema: app; Owner: taskpro_owner
--

CREATE FUNCTION app.my_permissions() RETURNS text[]
    LANGUAGE sql STABLE SECURITY DEFINER
    SET search_path TO ''
    AS $$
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


ALTER FUNCTION app.my_permissions() OWNER TO taskpro_owner;

--
-- Name: my_workspaces(); Type: FUNCTION; Schema: app; Owner: taskpro_owner
--

CREATE FUNCTION app.my_workspaces() RETURNS uuid[]
    LANGUAGE sql STABLE SECURITY DEFINER
    SET search_path TO ''
    AS $$
    select coalesce(array_agg(m.workspace_id), '{}')
    from public.workspace_members m
    join public.workspaces w on w.id = m.workspace_id and w.deleted_at is null
    where m.user_id = (select app.user_id()) and m.removed_at is null
  $$;


ALTER FUNCTION app.my_workspaces() OWNER TO taskpro_owner;

--
-- Name: next_event_number(uuid, integer); Type: FUNCTION; Schema: app; Owner: taskpro_owner
--

CREATE FUNCTION app.next_event_number(target uuid, how_many integer) RETURNS bigint
    LANGUAGE plpgsql
    SET search_path TO ''
    AS $$
  declare last_number bigint;
  begin
    if current_user = 'taskpro_app' then return app.take_event_numbers(target, how_many); end if;
    update public.workspace_counters set last_seq = last_seq + how_many where workspace_id = target returning last_seq into strict last_number;
    return last_number;
  end $$;


ALTER FUNCTION app.next_event_number(target uuid, how_many integer) OWNER TO taskpro_owner;

--
-- Name: note_deliveries(uuid, bigint, bigint); Type: FUNCTION; Schema: app; Owner: taskpro_owner
--

CREATE FUNCTION app.note_deliveries(workspace uuid, first bigint, last bigint) RETURNS void
    LANGUAGE sql SECURITY DEFINER
    SET search_path TO ''
    AS $$
    insert into public.webhook_deliveries (workspace_id, webhook_id, event_seq, event_kind, state, problem, finished_at)
    with new as materialized (
      select e.seq, e.kind, e.project_id, e.subject_id, app.webhook_hears(null, null, e) as everywhere, app.webhook_hears(null, e.project_id, e) as in_project
      from public.events e where e.workspace_id = workspace and e.seq between first and last and e.created_at = now()   -- only what this transaction has written
    ), hooks as materialized (
      select w.id, w.project_id, w.enabled, w.event_kinds,
        exists (select 1 from public.webhook_deliveries d where d.webhook_id = w.id and d.state = 'waiting' offset 4999) as is_full
      from public.webhooks w where w.workspace_id = workspace and (w.project_id is null or w.project_id in (select n.project_id from new n))
    )
    select workspace, w.id, n.seq, n.kind, case when f.fails then 'failed' else 'waiting' end, case when f.fails then 'too_many' end, case when f.fails then now() end
    from new n join hooks w on w.project_id is null or w.project_id = n.project_id
    cross join lateral (select w.is_full and n.kind <> 'webhook.tested' as fails) f
    where case when n.kind = 'webhook.tested' then n.subject_id = w.id
      else w.enabled and n.kind = any (w.event_kinds) and case when w.project_id is null then n.everywhere else n.in_project end end
    on conflict do nothing
  $$;


ALTER FUNCTION app.note_deliveries(workspace uuid, first bigint, last bigint) OWNER TO taskpro_owner;

--
-- Name: notification_workspace(uuid); Type: FUNCTION; Schema: app; Owner: taskpro_owner
--

CREATE FUNCTION app.notification_workspace(target uuid) RETURNS uuid
    LANGUAGE sql STABLE SECURITY DEFINER
    SET search_path TO ''
    AS $$ select n.workspace_id from public.notifications n where n.id = target and n.user_id = (select app.user_id()) $$;


ALTER FUNCTION app.notification_workspace(target uuid) OWNER TO taskpro_owner;

--
-- Name: open_invitations(uuid); Type: FUNCTION; Schema: app; Owner: taskpro_owner
--

CREATE FUNCTION app.open_invitations(person uuid) RETURNS uuid[]
    LANGUAGE sql STABLE SECURITY DEFINER
    SET search_path TO ''
    AS $$
    select coalesce(array_agg(i.id order by i.id), '{}') from public.invitations i
    where i.workspace_id = (select app.workspace_id()) and i.invited_by = person and i.accepted_at is null and i.cancelled_at is null
      and (person = (select app.user_id()) or (select app.can('members.manage')))
  $$;


ALTER FUNCTION app.open_invitations(person uuid) OWNER TO taskpro_owner;

--
-- Name: open_invitations_in(uuid, uuid); Type: FUNCTION; Schema: app; Owner: taskpro_owner
--

CREATE FUNCTION app.open_invitations_in(project uuid, person uuid) RETURNS uuid[]
    LANGUAGE sql STABLE SECURITY DEFINER
    SET search_path TO ''
    AS $$
    select coalesce(array_agg(i.id order by i.id), '{}') from public.invitations i
    where i.workspace_id = (select app.workspace_id()) and i.project_id = project and i.invited_by = person
      and i.accepted_at is null and i.cancelled_at is null
      and (person = (select app.user_id()) or project = any ((select app.projects_with('project.members'))::uuid[]))
  $$;


ALTER FUNCTION app.open_invitations_in(project uuid, person uuid) OWNER TO taskpro_owner;

--
-- Name: private_projects(); Type: FUNCTION; Schema: app; Owner: taskpro_owner
--

CREATE FUNCTION app.private_projects() RETURNS TABLE(id uuid, key text, name text, managers uuid[])
    LANGUAGE sql STABLE SECURITY DEFINER
    SET search_path TO ''
    AS $$
    select p.id, p.key, p.name,
           array(select pm.user_id from public.project_members pm where pm.project_id = p.id and pm.role = 'manager')
    from public.projects p
    where (select app.can('projects.join')) and p.workspace_id = (select app.workspace_id())
      and p.visibility = 'private' and p.deleted_at is null
  $$;


ALTER FUNCTION app.private_projects() OWNER TO taskpro_owner;

--
-- Name: project_access(); Type: FUNCTION; Schema: app; Owner: taskpro_owner
--

CREATE FUNCTION app.project_access() RETURNS TABLE(project_id uuid, permissions text[], archived boolean, deleted boolean)
    LANGUAGE sql STABLE SECURITY DEFINER
    SET search_path TO ''
    AS $$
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


ALTER FUNCTION app.project_access() OWNER TO taskpro_owner;

--
-- Name: project_member_after_change(); Type: FUNCTION; Schema: app; Owner: taskpro_owner
--

CREATE FUNCTION app.project_member_after_change() RETURNS trigger
    LANGUAGE plpgsql SECURITY DEFINER
    SET search_path TO ''
    AS $$
  begin
    if tg_op = 'DELETE' or new.role <> 'manager' and (new.role, new.role_id) is distinct from (old.role, old.role_id) then
      update public.invitations set cancelled_at = now()
        where workspace_id = old.workspace_id and project_id = old.project_id and invited_by = old.user_id
          and accepted_at is null and cancelled_at is null;
    end if;
    return null;
  end $$;


ALTER FUNCTION app.project_member_after_change() OWNER TO taskpro_owner;

--
-- Name: projects_with(text, boolean); Type: FUNCTION; Schema: app; Owner: taskpro_owner
--

CREATE FUNCTION app.projects_with(permission text, include_archived boolean DEFAULT false) RETURNS uuid[]
    LANGUAGE sql STABLE SECURITY DEFINER
    SET search_path TO ''
    AS $$
    select coalesce(array_agg(a.project_id), '{}') from app.project_access() a
    where permission = any (a.permissions) and not a.deleted and (include_archived or not a.archived)
  $$;


ALTER FUNCTION app.projects_with(permission text, include_archived boolean) OWNER TO taskpro_owner;

--
-- Name: replace_project_role(uuid, text, uuid); Type: FUNCTION; Schema: app; Owner: taskpro_owner
--

CREATE FUNCTION app.replace_project_role(old_role uuid, new_role text, new_role_id uuid) RETURNS bigint
    LANGUAGE plpgsql SECURITY DEFINER
    SET search_path TO ''
    AS $$
  declare takes text[]; gives text[]; n bigint;
  begin
    select r.permissions into takes from public.roles r where r.id = old_role and r.workspace_id = (select app.workspace_id()) and r.scope = 'project';
    if new_role_id is null then
      gives := app.fixed_role(new_role);
    else
      select r.permissions into gives from public.roles r where r.id = new_role_id and r.workspace_id = (select app.workspace_id()) and r.scope = 'project';
    end if;
    if not app.may_change_roles('project') or takes is null or gives is null then
      raise exception 'not allowed to replace this role' using errcode = '42501';
    end if;
    update public.project_members pm set role = new_role, role_id = new_role_id from app.project_access() a
      where a.project_id = pm.project_id and pm.workspace_id = (select app.workspace_id()) and pm.role_id = old_role
        and 'project.members' = any (a.permissions) and takes <@ a.permissions and gives <@ a.permissions;
    get diagnostics n = row_count;
    return n;
  end $$;


ALTER FUNCTION app.replace_project_role(old_role uuid, new_role text, new_role_id uuid) OWNER TO taskpro_owner;

--
-- Name: replace_webhook_secret(uuid, bytea); Type: FUNCTION; Schema: app; Owner: taskpro_owner
--

CREATE FUNCTION app.replace_webhook_secret(target uuid, new_secret bytea) RETURNS void
    LANGUAGE sql SECURITY DEFINER
    SET search_path TO ''
    AS $$
    update public.webhooks w
       set old_secret_sealed = w.secret_sealed, old_secret_until = now() + interval '24 hours',
           secret_sealed = new_secret, updated_at = now()
     where w.id = target and w.workspace_id = (select app.workspace_id())
       and case when w.project_id is null then app.can('webhooks.manage') else w.project_id = any (app.projects_with('project.manage')) end
  $$;


ALTER FUNCTION app.replace_webhook_secret(target uuid, new_secret bytea) OWNER TO taskpro_owner;

--
-- Name: role_after_change(); Type: FUNCTION; Schema: app; Owner: taskpro_owner
--

CREATE FUNCTION app.role_after_change() RETURNS trigger
    LANGUAGE plpgsql SECURITY DEFINER
    SET search_path TO ''
    AS $$
  begin
    update public.invitations i set cancelled_at = now()
      where i.workspace_id = new.workspace_id and i.accepted_at is null and i.cancelled_at is null
        and (exists (select 1 from public.workspace_members m
                     where m.workspace_id = i.workspace_id and m.user_id = i.invited_by and m.role_id = new.id)
             or exists (select 1 from public.project_members pm
                        where pm.project_id = i.project_id and pm.user_id = i.invited_by and pm.role_id = new.id));
    return null;
  end $$;


ALTER FUNCTION app.role_after_change() OWNER TO taskpro_owner;

--
-- Name: role_holders(uuid); Type: FUNCTION; Schema: app; Owner: taskpro_owner
--

CREATE FUNCTION app.role_holders(wanted uuid) RETURNS TABLE(user_id uuid, project_id uuid, reachable boolean)
    LANGUAGE sql STABLE SECURITY DEFINER
    SET search_path TO ''
    AS $$
    select m.user_id, null::uuid, true from public.workspace_members m
    where (select app.may_change_roles('workspace')) and m.workspace_id = (select app.workspace_id()) and m.role_id = wanted
    union all
    select pm.user_id, pm.project_id, coalesce('project.members' = any (a.permissions) and (not a.deleted or 'project.delete' = any (a.permissions)), false)
    from public.project_members pm left join app.project_access() a on a.project_id = pm.project_id
    where (select app.may_change_roles('project')) and pm.workspace_id = (select app.workspace_id()) and pm.role_id = wanted
  $$;


ALTER FUNCTION app.role_holders(wanted uuid) OWNER TO taskpro_owner;

--
-- Name: role_use(); Type: FUNCTION; Schema: app; Owner: taskpro_owner
--

CREATE FUNCTION app.role_use() RETURNS TABLE(role_id uuid, people bigint, projects bigint)
    LANGUAGE sql STABLE SECURITY DEFINER
    SET search_path TO ''
    AS $$
    select m.role_id, count(*), 0::bigint from public.workspace_members m
    where (select app.may_change_roles('workspace')) and m.workspace_id = (select app.workspace_id()) and m.role_id is not null group by m.role_id
    union all
    select pm.role_id, count(distinct pm.user_id), count(distinct pm.project_id) from public.project_members pm
    where (select app.may_change_roles('project')) and pm.workspace_id = (select app.workspace_id()) and pm.role_id is not null group by pm.role_id
  $$;


ALTER FUNCTION app.role_use() OWNER TO taskpro_owner;

--
-- Name: search_tasks(tsquery, integer, uuid, text, uuid); Type: FUNCTION; Schema: app; Owner: taskpro_owner
--

CREATE FUNCTION app.search_tasks(wanted tsquery, max_rows integer, only_project uuid, only_category text, only_assignee uuid) RETURNS TABLE(task_id uuid, comment_id uuid, score double precision, only_newest boolean)
    LANGUAGE sql STABLE SECURITY DEFINER
    SET search_path TO ''
    SET plan_cache_mode TO 'force_custom_plan'
    AS $$
    with task_hits as materialized (
      select t.id, t.search from public.tasks t
      where t.workspace_id = (select app.workspace_id())
        and t.project_id = any ((select app.projects_with('project.read', true))::uuid[])
        and (only_project is null or t.project_id = only_project)
        and (only_category is null or t.status_id in (select s.id from public.statuses s where s.category = only_category))
        and (only_assignee is null or t.assignee_id = only_assignee)
        and t.deleted_at is null and t.search @@ wanted
      order by t.id desc limit 2001
    ), comment_hits as materialized (
      select c.id, c.task_id, c.search from public.comments c
      join public.tasks t on t.id = c.task_id and t.deleted_at is null
      where c.workspace_id = (select app.workspace_id())
        and c.project_id = any ((select app.projects_with('project.read', true))::uuid[])
        and (only_project is null or c.project_id = only_project)
        and (only_category is null or t.status_id in (select s.id from public.statuses s where s.category = only_category))
        and (only_assignee is null or t.assignee_id = only_assignee)
        and c.search @@ wanted
      order by c.id desc limit 2001
    ), hits as (
      select id, null::uuid as comment,
        ts_rank(search, wanted) + case when ts_filter(search, '{a}') @@ wanted then 2 else 1 end as score from task_hits
      union all
      select task_id, id, ts_rank(search, wanted) from comment_hits
    ), best as (
      select distinct on (h.id) h.id, h.comment, h.score from hits h order by h.id, h.score desc, h.comment desc
    )
    select b.id, b.comment, b.score, (select count(*) from task_hits) > 2000 or (select count(*) from comment_hits) > 2000
    from best b order by b.score desc, b.id desc limit least(max_rows, 100)
  $$;


ALTER FUNCTION app.search_tasks(wanted tsquery, max_rows integer, only_project uuid, only_category text, only_assignee uuid) OWNER TO taskpro_owner;

--
-- Name: take_event_numbers(uuid, integer); Type: FUNCTION; Schema: app; Owner: taskpro_owner
--

CREATE FUNCTION app.take_event_numbers(target uuid, how_many integer) RETURNS bigint
    LANGUAGE plpgsql SECURITY DEFINER
    SET search_path TO ''
    AS $$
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


ALTER FUNCTION app.take_event_numbers(target uuid, how_many integer) OWNER TO taskpro_owner;

--
-- Name: take_task_numbers(uuid, integer); Type: FUNCTION; Schema: app; Owner: taskpro_owner
--

CREATE FUNCTION app.take_task_numbers(target uuid, how_many integer) RETURNS integer
    LANGUAGE plpgsql SECURITY DEFINER
    SET search_path TO ''
    AS $$
  declare first_number int;
  begin
    if how_many not between 1 and 1000 or not (target = any (app.projects_with('tasks.create'))) then
      raise exception 'not allowed to add tasks here' using errcode = '42501';
    end if;
    update public.projects set next_number = next_number + how_many
      where id = target returning next_number - how_many into first_number;
    return first_number;
  end $$;


ALTER FUNCTION app.take_task_numbers(target uuid, how_many integer) OWNER TO taskpro_owner;

--
-- Name: task_before_write(); Type: FUNCTION; Schema: app; Owner: taskpro_owner
--

CREATE FUNCTION app.task_before_write() RETURNS trigger
    LANGUAGE plpgsql SECURITY DEFINER
    SET search_path TO ''
    AS $$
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


ALTER FUNCTION app.task_before_write() OWNER TO taskpro_owner;

--
-- Name: user_id(); Type: FUNCTION; Schema: app; Owner: taskpro_owner
--

CREATE FUNCTION app.user_id() RETURNS uuid
    LANGUAGE sql STABLE
    SET search_path TO ''
    AS $$ select nullif(current_setting('app.user_id', true), '')::uuid $$;


ALTER FUNCTION app.user_id() OWNER TO taskpro_owner;

SET default_tablespace = '';

SET default_table_access_method = heap;

--
-- Name: events; Type: TABLE; Schema: public; Owner: taskpro_owner
--

CREATE TABLE public.events (
    workspace_id uuid NOT NULL,
    seq bigint NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    kind text NOT NULL,
    audience text NOT NULL,
    is_audit boolean DEFAULT false NOT NULL,
    project_id uuid,
    task_id uuid,
    person_id uuid,
    actor_id uuid,
    via text NOT NULL,
    subject_id uuid,
    subject_version integer,
    data jsonb DEFAULT '{}'::jsonb NOT NULL,
    request_id uuid,
    ip inet,
    CONSTRAINT events_audience_check CHECK ((audience = ANY (ARRAY['project'::text, 'workspace'::text, 'members'::text, 'person'::text, 'admins'::text]))),
    CONSTRAINT events_check CHECK (((audience <> 'project'::text) OR (project_id IS NOT NULL))),
    CONSTRAINT events_check1 CHECK (((audience <> 'person'::text) OR (person_id IS NOT NULL))),
    CONSTRAINT events_check2 CHECK (((audience <> 'admins'::text) OR is_audit)),
    CONSTRAINT events_via_check CHECK ((via = ANY (ARRAY['web'::text, 'app'::text, 'token'::text, 'import'::text, 'system'::text])))
);


ALTER TABLE public.events OWNER TO taskpro_owner;

--
-- Name: webhook_hears(uuid, uuid, public.events); Type: FUNCTION; Schema: app; Owner: taskpro_owner
--

CREATE FUNCTION app.webhook_hears(hook uuid, hook_project uuid, e public.events) RETURNS boolean
    LANGUAGE sql STABLE SECURITY DEFINER
    SET search_path TO ''
    AS $$
    select case
      when e.kind = 'webhook.tested' then e.subject_id = hook
      when e.kind like 'member.%' then hook_project is null
      -- a link names a second task, which has to be as visible as the first
      when e.kind in ('task.linked', 'task.unlinked') then app.webhook_sees(hook_project, e.project_id) and exists (select 1 from public.tasks t
        where t.id = (e.data ->> 'other_task_id')::uuid and app.webhook_sees(hook_project, t.project_id))
      else e.audience = 'project' and app.webhook_sees(hook_project, e.project_id) end
  $$;


ALTER FUNCTION app.webhook_hears(hook uuid, hook_project uuid, e public.events) OWNER TO taskpro_owner;

--
-- Name: webhook_sees(uuid, uuid); Type: FUNCTION; Schema: app; Owner: taskpro_owner
--

CREATE FUNCTION app.webhook_sees(hook_project uuid, project uuid) RETURNS boolean
    LANGUAGE sql STABLE SECURITY DEFINER
    SET search_path TO ''
    AS $$
    select exists (select 1 from public.projects p where p.id = project and p.deleted_at is null
      and case when hook_project is null then p.visibility = 'workspace' else p.id = hook_project end)
  $$;


ALTER FUNCTION app.webhook_sees(hook_project uuid, project uuid) OWNER TO taskpro_owner;

--
-- Name: workspace_id(); Type: FUNCTION; Schema: app; Owner: taskpro_owner
--

CREATE FUNCTION app.workspace_id() RETURNS uuid
    LANGUAGE sql STABLE SECURITY DEFINER
    SET search_path TO ''
    AS $$
    select m.workspace_id
    from public.workspace_members m
    join public.workspaces w on w.id = m.workspace_id and w.deleted_at is null
    where m.workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid
      and m.user_id = (select app.user_id())
      and m.removed_at is null
  $$;


ALTER FUNCTION app.workspace_id() OWNER TO taskpro_owner;

--
-- Name: workspace_sizes(); Type: FUNCTION; Schema: app; Owner: taskpro_owner
--

CREATE FUNCTION app.workspace_sizes() RETURNS TABLE(workspace_id uuid, people bigint, tasks bigint, file_bytes numeric)
    LANGUAGE sql STABLE SECURITY DEFINER
    SET search_path TO ''
    AS $$
    select w.id,
           (select count(*) from public.workspace_members m where m.workspace_id = w.id and m.removed_at is null),
           (select count(*) from public.tasks t where t.workspace_id = w.id and t.deleted_at is null),
           (select coalesce(sum(f.size_bytes), 0) from public.files f where f.workspace_id = w.id and f.deleted_at is null)
    from public.workspaces w
    where exists (select 1 from auth.users u where u.id = (select app.user_id()) and u.is_instance_admin and u.deactivated_at is null)
  $$;


ALTER FUNCTION app.workspace_sizes() OWNER TO taskpro_owner;

--
-- Name: river_job_state_in_bitmask(bit, river.river_job_state); Type: FUNCTION; Schema: river; Owner: taskpro_owner
--

CREATE FUNCTION river.river_job_state_in_bitmask(bitmask bit, state river.river_job_state) RETURNS boolean
    LANGUAGE sql IMMUTABLE
    AS $$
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


ALTER FUNCTION river.river_job_state_in_bitmask(bitmask bit, state river.river_job_state) OWNER TO taskpro_owner;

--
-- Name: api_tokens; Type: TABLE; Schema: auth; Owner: taskpro_owner
--

CREATE TABLE auth.api_tokens (
    id uuid DEFAULT uuidv7() NOT NULL,
    user_id uuid NOT NULL,
    workspace_id uuid NOT NULL,
    name text NOT NULL,
    token_hash bytea NOT NULL,
    scopes text[] NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    expires_at timestamp with time zone NOT NULL,
    last_used_at timestamp with time zone,
    revoked_at timestamp with time zone,
    CONSTRAINT api_tokens_name_check CHECK (((length(name) >= 1) AND (length(name) <= 80))),
    CONSTRAINT api_tokens_scopes_check CHECK (((cardinality(scopes) > 0) AND (scopes <@ ARRAY['read'::text, 'write'::text, 'manage'::text])))
);


ALTER TABLE auth.api_tokens OWNER TO taskpro_owner;

--
-- Name: auth_codes; Type: TABLE; Schema: auth; Owner: taskpro_owner
--

CREATE TABLE auth.auth_codes (
    code_hash bytea NOT NULL,
    user_id uuid NOT NULL,
    client_id text NOT NULL,
    redirect_uri text NOT NULL,
    code_challenge text NOT NULL,
    device_name text,
    through_sso boolean NOT NULL,
    expires_at timestamp with time zone NOT NULL,
    used_at timestamp with time zone
);


ALTER TABLE auth.auth_codes OWNER TO taskpro_owner;

--
-- Name: devices; Type: TABLE; Schema: auth; Owner: taskpro_owner
--

CREATE TABLE auth.devices (
    id uuid DEFAULT uuidv7() NOT NULL,
    user_id uuid NOT NULL,
    session_id uuid NOT NULL,
    platform text NOT NULL,
    push_handle text NOT NULL,
    read_key_hash bytea NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    failed_at timestamp with time zone,
    CONSTRAINT devices_platform_check CHECK ((platform = ANY (ARRAY['ios'::text, 'android'::text])))
);


ALTER TABLE auth.devices OWNER TO taskpro_owner;

--
-- Name: email_tokens; Type: TABLE; Schema: auth; Owner: taskpro_owner
--

CREATE TABLE auth.email_tokens (
    id uuid DEFAULT uuidv7() NOT NULL,
    user_id uuid NOT NULL,
    purpose text NOT NULL,
    new_email text,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    expires_at timestamp with time zone NOT NULL,
    used_at timestamp with time zone,
    CONSTRAINT email_tokens_purpose_check CHECK ((purpose = ANY (ARRAY['reset_password'::text, 'change_email'::text, 'stop_email_change'::text])))
);


ALTER TABLE auth.email_tokens OWNER TO taskpro_owner;

--
-- Name: identity_providers; Type: TABLE; Schema: auth; Owner: taskpro_owner
--

CREATE TABLE auth.identity_providers (
    id uuid DEFAULT uuidv7() NOT NULL,
    name text NOT NULL,
    issuer text NOT NULL,
    client_id text NOT NULL,
    client_secret_sealed bytea NOT NULL,
    email_domains text[] DEFAULT '{}'::text[] NOT NULL,
    vouches_for_addresses boolean DEFAULT false NOT NULL,
    creates_accounts boolean DEFAULT false NOT NULL,
    default_workspace_id uuid,
    enabled boolean DEFAULT false NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT identity_providers_issuer_check CHECK ((issuer ~ '^https://'::text)),
    CONSTRAINT identity_providers_name_check CHECK (((length(name) >= 1) AND (length(name) <= 60)))
);


ALTER TABLE auth.identity_providers OWNER TO taskpro_owner;

--
-- Name: instance_settings; Type: TABLE; Schema: auth; Owner: taskpro_owner
--

CREATE TABLE auth.instance_settings (
    only_row boolean DEFAULT true NOT NULL,
    name text DEFAULT 'Taskpro'::text NOT NULL,
    setup_completed_at timestamp with time zone,
    feed_epoch uuid DEFAULT uuidv7() NOT NULL,
    min_password_length integer DEFAULT 15 NOT NULL,
    password_sign_in boolean DEFAULT true NOT NULL,
    totp_required boolean DEFAULT false NOT NULL,
    who_creates_workspaces text DEFAULT 'admins'::text NOT NULL,
    push_enabled boolean DEFAULT false NOT NULL,
    security_log_days integer DEFAULT 365 NOT NULL,
    update_check boolean DEFAULT false NOT NULL,
    maintenance_since timestamp with time zone,
    last_backup_at timestamp with time zone,
    last_backup_bytes bigint,
    last_trial_at timestamp with time zone,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    last_backup_missing integer DEFAULT 0 NOT NULL,
    CONSTRAINT instance_settings_min_password_length_check CHECK (((min_password_length >= 8) AND (min_password_length <= 64))),
    CONSTRAINT instance_settings_only_row_check CHECK (only_row),
    CONSTRAINT instance_settings_security_log_days_check CHECK (((security_log_days >= 30) AND (security_log_days <= 3650))),
    CONSTRAINT instance_settings_who_creates_workspaces_check CHECK ((who_creates_workspaces = ANY (ARRAY['admins'::text, 'everyone'::text])))
);


ALTER TABLE auth.instance_settings OWNER TO taskpro_owner;

--
-- Name: lost_contents; Type: TABLE; Schema: auth; Owner: taskpro_owner
--

CREATE TABLE auth.lost_contents (
    storage_key text NOT NULL,
    since timestamp with time zone NOT NULL
);


ALTER TABLE auth.lost_contents OWNER TO taskpro_owner;

--
-- Name: recovery_codes; Type: TABLE; Schema: auth; Owner: taskpro_owner
--

CREATE TABLE auth.recovery_codes (
    user_id uuid NOT NULL,
    code_hash bytea NOT NULL,
    used_at timestamp with time zone
);


ALTER TABLE auth.recovery_codes OWNER TO taskpro_owner;

--
-- Name: refresh_tokens; Type: TABLE; Schema: auth; Owner: taskpro_owner
--

CREATE TABLE auth.refresh_tokens (
    token_hash bytea NOT NULL,
    session_id uuid NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    expires_at timestamp with time zone NOT NULL,
    used_at timestamp with time zone
);


ALTER TABLE auth.refresh_tokens OWNER TO taskpro_owner;

--
-- Name: retired_keys; Type: TABLE; Schema: auth; Owner: taskpro_owner
--

CREATE TABLE auth.retired_keys (
    fingerprint bytea NOT NULL,
    retired_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT retired_keys_fingerprint_check CHECK ((octet_length(fingerprint) = 32))
);


ALTER TABLE auth.retired_keys OWNER TO taskpro_owner;

--
-- Name: security_events; Type: TABLE; Schema: auth; Owner: taskpro_owner
--

CREATE TABLE auth.security_events (
    id uuid DEFAULT uuidv7() NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    kind text NOT NULL,
    user_id uuid,
    actor_id uuid,
    ip inet,
    user_agent text,
    data jsonb DEFAULT '{}'::jsonb NOT NULL
);


ALTER TABLE auth.security_events OWNER TO taskpro_owner;

--
-- Name: sessions; Type: TABLE; Schema: auth; Owner: taskpro_owner
--

CREATE TABLE auth.sessions (
    id uuid DEFAULT uuidv7() NOT NULL,
    user_id uuid NOT NULL,
    kind text NOT NULL,
    token_hash bytea NOT NULL,
    token_expires_at timestamp with time zone NOT NULL,
    expires_at timestamp with time zone NOT NULL,
    needs_totp boolean DEFAULT false NOT NULL,
    through_sso boolean DEFAULT false NOT NULL,
    confirmed_at timestamp with time zone DEFAULT now() NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    last_seen_at timestamp with time zone DEFAULT now() NOT NULL,
    ip inet,
    user_agent text,
    device_name text,
    ended_at timestamp with time zone,
    CONSTRAINT sessions_kind_check CHECK ((kind = ANY (ARRAY['web'::text, 'app'::text])))
);


ALTER TABLE auth.sessions OWNER TO taskpro_owner;

--
-- Name: throttles; Type: TABLE; Schema: auth; Owner: taskpro_owner
--

CREATE UNLOGGED TABLE auth.throttles (
    key text NOT NULL,
    hits integer DEFAULT 1 NOT NULL,
    window_start timestamp with time zone DEFAULT now() NOT NULL,
    blocked_until timestamp with time zone
);


ALTER TABLE auth.throttles OWNER TO taskpro_owner;

--
-- Name: totp; Type: TABLE; Schema: auth; Owner: taskpro_owner
--

CREATE TABLE auth.totp (
    user_id uuid NOT NULL,
    secret_sealed bytea NOT NULL,
    activated_at timestamp with time zone,
    last_counter bigint DEFAULT 0 NOT NULL
);


ALTER TABLE auth.totp OWNER TO taskpro_owner;

--
-- Name: user_identities; Type: TABLE; Schema: auth; Owner: taskpro_owner
--

CREATE TABLE auth.user_identities (
    provider_id uuid NOT NULL,
    subject text NOT NULL,
    user_id uuid NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    last_used_at timestamp with time zone
);


ALTER TABLE auth.user_identities OWNER TO taskpro_owner;

--
-- Name: users; Type: TABLE; Schema: auth; Owner: taskpro_owner
--

CREATE TABLE auth.users (
    id uuid DEFAULT uuidv7() NOT NULL,
    email text NOT NULL,
    name text NOT NULL,
    password_hash text,
    locale text DEFAULT 'en'::text NOT NULL,
    timezone text DEFAULT 'UTC'::text NOT NULL,
    avatar_key text,
    is_instance_admin boolean DEFAULT false NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    deactivated_at timestamp with time zone,
    deleted_at timestamp with time zone,
    avatar_sha256 bytea,
    CONSTRAINT users_avatar_sha256_check CHECK ((octet_length(avatar_sha256) = 32)),
    CONSTRAINT users_check CHECK (((avatar_key IS NULL) = (avatar_sha256 IS NULL))),
    CONSTRAINT users_email_check CHECK (((email = lower(email)) AND ((length(email) >= 3) AND (length(email) <= 254)))),
    CONSTRAINT users_name_check CHECK (((length(name) >= 1) AND (length(name) <= 100)))
);


ALTER TABLE auth.users OWNER TO taskpro_owner;

--
-- Name: comments; Type: TABLE; Schema: public; Owner: taskpro_owner
--

CREATE TABLE public.comments (
    id uuid DEFAULT uuidv7() NOT NULL,
    workspace_id uuid NOT NULL,
    project_id uuid NOT NULL,
    task_id uuid NOT NULL,
    author_id uuid NOT NULL,
    external_author text,
    body text NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    edited_at timestamp with time zone,
    search tsvector GENERATED ALWAYS AS (to_tsvector('simple'::regconfig, body)) STORED,
    CONSTRAINT comments_body_check CHECK (((length(body) >= 1) AND (length(body) <= 50000)))
);


ALTER TABLE public.comments OWNER TO taskpro_owner;

--
-- Name: custom_fields; Type: TABLE; Schema: public; Owner: taskpro_owner
--

CREATE TABLE public.custom_fields (
    id uuid DEFAULT uuidv7() NOT NULL,
    workspace_id uuid NOT NULL,
    name text NOT NULL,
    kind text NOT NULL,
    options jsonb DEFAULT '[]'::jsonb NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    archived_at timestamp with time zone,
    CONSTRAINT custom_fields_kind_check CHECK ((kind = ANY (ARRAY['text'::text, 'number'::text, 'date'::text, 'select'::text, 'multi_select'::text, 'checkbox'::text, 'url'::text, 'person'::text]))),
    CONSTRAINT custom_fields_name_check CHECK (((length(name) >= 1) AND (length(name) <= 60))),
    CONSTRAINT custom_fields_options_check CHECK ((jsonb_typeof(options) = 'array'::text))
);


ALTER TABLE public.custom_fields OWNER TO taskpro_owner;

--
-- Name: exports; Type: TABLE; Schema: public; Owner: taskpro_owner
--

CREATE TABLE public.exports (
    id uuid DEFAULT uuidv7() NOT NULL,
    workspace_id uuid,
    user_id uuid NOT NULL,
    kind text NOT NULL,
    project_id uuid,
    state text DEFAULT 'waiting'::text NOT NULL,
    storage_key text,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    expires_at timestamp with time zone DEFAULT (now() + '7 days'::interval) NOT NULL,
    size_bytes bigint,
    problem text,
    tries integer DEFAULT 0 NOT NULL,
    beat_at timestamp with time zone,
    CONSTRAINT exports_kind_check CHECK ((kind = ANY (ARRAY['project'::text, 'workspace'::text, 'audit'::text, 'personal'::text]))),
    CONSTRAINT exports_state_check CHECK ((state = ANY (ARRAY['waiting'::text, 'running'::text, 'finished'::text, 'failed'::text])))
);


ALTER TABLE public.exports OWNER TO taskpro_owner;

--
-- Name: files; Type: TABLE; Schema: public; Owner: taskpro_owner
--

CREATE TABLE public.files (
    id uuid DEFAULT uuidv7() NOT NULL,
    workspace_id uuid NOT NULL,
    project_id uuid,
    task_id uuid,
    comment_id uuid,
    uploaded_by uuid NOT NULL,
    name text NOT NULL,
    content_type text NOT NULL,
    size_bytes bigint NOT NULL,
    sha256 bytea NOT NULL,
    storage_key text NOT NULL,
    width integer,
    height integer,
    has_thumbnail boolean DEFAULT false NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    deleted_at timestamp with time zone,
    turning smallint DEFAULT 1 NOT NULL,
    CONSTRAINT files_check CHECK (((project_id IS NULL) = (task_id IS NULL))),
    CONSTRAINT files_check1 CHECK (((comment_id IS NULL) OR (task_id IS NOT NULL))),
    CONSTRAINT files_name_check CHECK (((length(name) >= 1) AND (length(name) <= 255))),
    CONSTRAINT files_sha256_check CHECK ((octet_length(sha256) = 32)),
    CONSTRAINT files_size_bytes_check CHECK ((size_bytes >= 0)),
    CONSTRAINT files_turning_check CHECK (((turning >= 1) AND (turning <= 8)))
);


ALTER TABLE public.files OWNER TO taskpro_owner;

--
-- Name: goose_db_version; Type: TABLE; Schema: public; Owner: taskpro_owner
--

CREATE TABLE public.goose_db_version (
    id integer NOT NULL,
    version_id bigint NOT NULL,
    is_applied boolean NOT NULL,
    tstamp timestamp without time zone DEFAULT now() NOT NULL
);


ALTER TABLE public.goose_db_version OWNER TO taskpro_owner;

--
-- Name: goose_db_version_id_seq; Type: SEQUENCE; Schema: public; Owner: taskpro_owner
--

ALTER TABLE public.goose_db_version ALTER COLUMN id ADD GENERATED BY DEFAULT AS IDENTITY (
    SEQUENCE NAME public.goose_db_version_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1
);


--
-- Name: idempotency_keys; Type: TABLE; Schema: public; Owner: taskpro_owner
--

CREATE TABLE public.idempotency_keys (
    user_id uuid NOT NULL,
    key text NOT NULL,
    request_hash bytea NOT NULL,
    response_status integer,
    response_body jsonb,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT idempotency_keys_key_check CHECK (((length(key) >= 8) AND (length(key) <= 100)))
);


ALTER TABLE public.idempotency_keys OWNER TO taskpro_owner;

--
-- Name: import_items; Type: TABLE; Schema: public; Owner: taskpro_owner
--

CREATE TABLE public.import_items (
    import_id uuid NOT NULL,
    workspace_id uuid NOT NULL,
    kind text NOT NULL,
    source_id text NOT NULL,
    target_id uuid,
    problem text,
    version integer,
    stamp text,
    CONSTRAINT import_items_kind_check CHECK ((kind = ANY (ARRAY['project'::text, 'task'::text, 'comment'::text, 'file'::text, 'link'::text])))
);


ALTER TABLE public.import_items OWNER TO taskpro_owner;

--
-- Name: imports; Type: TABLE; Schema: public; Owner: taskpro_owner
--

CREATE TABLE public.imports (
    id uuid DEFAULT uuidv7() NOT NULL,
    workspace_id uuid NOT NULL,
    source text NOT NULL,
    state text DEFAULT 'draft'::text NOT NULL,
    options jsonb DEFAULT '{}'::jsonb NOT NULL,
    mapping jsonb DEFAULT '{}'::jsonb NOT NULL,
    credentials_sealed bytea,
    total integer,
    done integer DEFAULT 0 NOT NULL,
    failed integer DEFAULT 0 NOT NULL,
    created_by uuid NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    finished_at timestamp with time zone,
    file_name text,
    content_key text,
    found jsonb DEFAULT '{}'::jsonb NOT NULL,
    result jsonb DEFAULT '{}'::jsonb NOT NULL,
    problem text,
    is_trial boolean DEFAULT false NOT NULL,
    has_secret boolean GENERATED ALWAYS AS ((credentials_sealed IS NOT NULL)) STORED NOT NULL,
    run integer DEFAULT 0 NOT NULL,
    stalls integer DEFAULT 0 NOT NULL,
    beat_at timestamp with time zone,
    CONSTRAINT imports_source_check CHECK ((source = ANY (ARRAY['csv'::text, 'jira'::text, 'taskpro'::text]))),
    CONSTRAINT imports_state_check CHECK ((state = ANY (ARRAY['draft'::text, 'ready'::text, 'running'::text, 'finished'::text, 'failed'::text, 'cancelled'::text])))
);


ALTER TABLE public.imports OWNER TO taskpro_owner;

--
-- Name: invitations; Type: TABLE; Schema: public; Owner: taskpro_owner
--

CREATE TABLE public.invitations (
    id uuid DEFAULT uuidv7() NOT NULL,
    workspace_id uuid NOT NULL,
    email text NOT NULL,
    role text NOT NULL,
    project_id uuid,
    project_role text,
    invited_by uuid NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    last_sent_at timestamp with time zone,
    expires_at timestamp with time zone NOT NULL,
    accepted_at timestamp with time zone,
    accepted_by uuid,
    cancelled_at timestamp with time zone,
    CONSTRAINT invitations_check CHECK (((project_id IS NULL) = (project_role IS NULL))),
    CONSTRAINT invitations_check1 CHECK (((role <> 'guest'::text) OR (project_id IS NOT NULL))),
    CONSTRAINT invitations_email_check CHECK ((email = lower(email))),
    CONSTRAINT invitations_project_role_check CHECK ((project_role = ANY (ARRAY['manager'::text, 'contributor'::text, 'commenter'::text, 'viewer'::text]))),
    CONSTRAINT invitations_role_check CHECK ((role = ANY (ARRAY['admin'::text, 'member'::text, 'guest'::text])))
);


ALTER TABLE public.invitations OWNER TO taskpro_owner;

--
-- Name: labels; Type: TABLE; Schema: public; Owner: taskpro_owner
--

CREATE TABLE public.labels (
    id uuid DEFAULT uuidv7() NOT NULL,
    workspace_id uuid NOT NULL,
    name text NOT NULL,
    color text NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT labels_color_check CHECK ((color = ANY (ARRAY['gray'::text, 'blue'::text, 'cyan'::text, 'green'::text, 'amber'::text, 'red'::text, 'pink'::text, 'violet'::text]))),
    CONSTRAINT labels_name_check CHECK (((length(name) >= 1) AND (length(name) <= 40)))
);


ALTER TABLE public.labels OWNER TO taskpro_owner;

--
-- Name: notification_settings; Type: TABLE; Schema: public; Owner: taskpro_owner
--

CREATE TABLE public.notification_settings (
    workspace_id uuid NOT NULL,
    user_id uuid NOT NULL,
    settings jsonb NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT notification_settings_settings_check CHECK ((jsonb_typeof(settings) = 'object'::text))
);


ALTER TABLE public.notification_settings OWNER TO taskpro_owner;

--
-- Name: notifications; Type: TABLE; Schema: public; Owner: taskpro_owner
--

CREATE TABLE public.notifications (
    id uuid DEFAULT uuidv7() NOT NULL,
    workspace_id uuid NOT NULL,
    user_id uuid NOT NULL,
    kind text NOT NULL,
    project_id uuid,
    task_id uuid,
    actor_id uuid,
    event_seq bigint,
    dedupe_key text NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    read_at timestamp with time zone,
    emailed_at timestamp with time zone,
    pushed_at timestamp with time zone,
    tasks integer DEFAULT 1 NOT NULL,
    CONSTRAINT notifications_kind_check CHECK ((kind = ANY (ARRAY['assigned'::text, 'mentioned'::text, 'commented'::text, 'status_changed'::text, 'due_soon'::text, 'overdue'::text, 'added_to_project'::text]))),
    CONSTRAINT notifications_tasks_check CHECK ((tasks > 0))
);


ALTER TABLE public.notifications OWNER TO taskpro_owner;

--
-- Name: workspace_members; Type: TABLE; Schema: public; Owner: taskpro_owner
--

CREATE TABLE public.workspace_members (
    workspace_id uuid NOT NULL,
    user_id uuid NOT NULL,
    role text NOT NULL,
    role_id uuid,
    joined_at timestamp with time zone DEFAULT now() NOT NULL,
    removed_at timestamp with time zone,
    CONSTRAINT workspace_members_check CHECK (((role_id IS NULL) OR (role = 'member'::text))),
    CONSTRAINT workspace_members_role_check CHECK ((role = ANY (ARRAY['owner'::text, 'admin'::text, 'member'::text, 'guest'::text])))
);


ALTER TABLE public.workspace_members OWNER TO taskpro_owner;

--
-- Name: people; Type: VIEW; Schema: public; Owner: taskpro_owner
--

CREATE VIEW public.people WITH (security_barrier='true') AS
 SELECT u.id,
    u.name,
    u.avatar_key,
    m.role,
    m.role_id,
    m.removed_at,
    u.deactivated_at,
        CASE
            WHEN ((m.removed_at IS NULL) AND ( SELECT app.can('members.read'::text) AS can)) THEN u.email
            ELSE NULL::text
        END AS email
   FROM (auth.users u
     JOIN public.workspace_members m ON ((m.user_id = u.id)))
  WHERE ((m.workspace_id = ( SELECT app.workspace_id() AS workspace_id)) AND (( SELECT app.is_full_member() AS is_full_member) OR (u.id = ANY (( SELECT app.known_people() AS known_people)::uuid[]))));


ALTER VIEW public.people OWNER TO taskpro_owner;

--
-- Name: project_fields; Type: TABLE; Schema: public; Owner: taskpro_owner
--

CREATE TABLE public.project_fields (
    workspace_id uuid NOT NULL,
    project_id uuid NOT NULL,
    field_id uuid NOT NULL,
    "position" integer NOT NULL,
    required boolean DEFAULT false NOT NULL
);


ALTER TABLE public.project_fields OWNER TO taskpro_owner;

--
-- Name: project_members; Type: TABLE; Schema: public; Owner: taskpro_owner
--

CREATE TABLE public.project_members (
    workspace_id uuid NOT NULL,
    project_id uuid NOT NULL,
    user_id uuid NOT NULL,
    role text NOT NULL,
    role_id uuid,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT project_members_check CHECK (((role_id IS NULL) OR (role = 'viewer'::text))),
    CONSTRAINT project_members_role_check CHECK ((role = ANY (ARRAY['manager'::text, 'contributor'::text, 'commenter'::text, 'viewer'::text])))
);


ALTER TABLE public.project_members OWNER TO taskpro_owner;

--
-- Name: projects; Type: TABLE; Schema: public; Owner: taskpro_owner
--

CREATE TABLE public.projects (
    id uuid DEFAULT uuidv7() NOT NULL,
    workspace_id uuid NOT NULL,
    key text NOT NULL,
    name text NOT NULL,
    description text DEFAULT ''::text NOT NULL,
    visibility text DEFAULT 'workspace'::text NOT NULL,
    default_role text DEFAULT 'contributor'::text NOT NULL,
    next_number integer DEFAULT 1 NOT NULL,
    created_by uuid NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    archived_at timestamp with time zone,
    deleted_at timestamp with time zone,
    CONSTRAINT projects_default_role_check CHECK ((default_role = ANY (ARRAY['contributor'::text, 'commenter'::text, 'viewer'::text]))),
    CONSTRAINT projects_description_check CHECK ((length(description) <= 20000)),
    CONSTRAINT projects_key_check CHECK ((key ~ '^[A-Z][A-Z0-9]{1,9}$'::text)),
    CONSTRAINT projects_name_check CHECK (((length(name) >= 1) AND (length(name) <= 120))),
    CONSTRAINT projects_next_number_check CHECK ((next_number > 0)),
    CONSTRAINT projects_visibility_check CHECK ((visibility = ANY (ARRAY['workspace'::text, 'private'::text])))
);


ALTER TABLE public.projects OWNER TO taskpro_owner;

--
-- Name: roles; Type: TABLE; Schema: public; Owner: taskpro_owner
--

CREATE TABLE public.roles (
    id uuid DEFAULT uuidv7() NOT NULL,
    workspace_id uuid NOT NULL,
    scope text NOT NULL,
    name text NOT NULL,
    permissions text[] NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT roles_check CHECK (
CASE scope
    WHEN 'workspace'::text THEN (('workspace.read'::text = ANY (permissions)) AND (('members.read'::text = ANY (permissions)) OR (NOT (permissions && ARRAY['members.manage'::text, 'invitations.manage'::text, 'roles.manage'::text]))) AND (permissions <@ ARRAY['workspace.read'::text, 'members.read'::text, 'views.own'::text, 'labels.create'::text, 'projects.create'::text, 'labels.manage'::text, 'types.manage'::text, 'fields.manage'::text, 'invitations.manage'::text, 'members.manage'::text, 'roles.manage'::text, 'projects.manage_open'::text, 'projects.join'::text, 'imports.run'::text, 'workspace.export'::text, 'webhooks.manage'::text, 'audit.read'::text, 'workspace.manage'::text]))
    ELSE (('project.read'::text = ANY (permissions)) AND (permissions <@ ARRAY['project.read'::text, 'comments.write'::text, 'files.write'::text, 'tasks.create'::text, 'tasks.edit'::text, 'tasks.delete'::text, 'comments.moderate'::text, 'tasks.purge'::text, 'project.export'::text, 'project.members'::text, 'project.manage'::text, 'project.delete'::text]) AND (('tasks.edit'::text = ANY (permissions)) OR (NOT (permissions && ARRAY['tasks.delete'::text, 'tasks.purge'::text, 'project.manage'::text]))))
END),
    CONSTRAINT roles_name_check CHECK (((length(name) >= 1) AND (length(name) <= 40))),
    CONSTRAINT roles_scope_check CHECK ((scope = ANY (ARRAY['workspace'::text, 'project'::text])))
);


ALTER TABLE public.roles OWNER TO taskpro_owner;

--
-- Name: statuses; Type: TABLE; Schema: public; Owner: taskpro_owner
--

CREATE TABLE public.statuses (
    id uuid DEFAULT uuidv7() NOT NULL,
    workspace_id uuid NOT NULL,
    project_id uuid NOT NULL,
    name text NOT NULL,
    category text NOT NULL,
    color text NOT NULL,
    "position" integer NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT statuses_category_check CHECK ((category = ANY (ARRAY['backlog'::text, 'todo'::text, 'in_progress'::text, 'done'::text, 'cancelled'::text]))),
    CONSTRAINT statuses_color_check CHECK ((color = ANY (ARRAY['gray'::text, 'blue'::text, 'cyan'::text, 'green'::text, 'amber'::text, 'red'::text, 'pink'::text, 'violet'::text]))),
    CONSTRAINT statuses_name_check CHECK (((length(name) >= 1) AND (length(name) <= 40)))
);


ALTER TABLE public.statuses OWNER TO taskpro_owner;

--
-- Name: task_aliases; Type: TABLE; Schema: public; Owner: taskpro_owner
--

CREATE TABLE public.task_aliases (
    workspace_id uuid NOT NULL,
    alias text NOT NULL,
    project_id uuid NOT NULL,
    task_id uuid NOT NULL,
    CONSTRAINT task_aliases_alias_check CHECK ((alias = upper(alias)))
);


ALTER TABLE public.task_aliases OWNER TO taskpro_owner;

--
-- Name: task_labels; Type: TABLE; Schema: public; Owner: taskpro_owner
--

CREATE TABLE public.task_labels (
    workspace_id uuid NOT NULL,
    project_id uuid NOT NULL,
    task_id uuid NOT NULL,
    label_id uuid NOT NULL
);


ALTER TABLE public.task_labels OWNER TO taskpro_owner;

--
-- Name: task_links; Type: TABLE; Schema: public; Owner: taskpro_owner
--

CREATE TABLE public.task_links (
    id uuid DEFAULT uuidv7() NOT NULL,
    workspace_id uuid NOT NULL,
    from_project_id uuid NOT NULL,
    from_task_id uuid NOT NULL,
    to_project_id uuid NOT NULL,
    to_task_id uuid NOT NULL,
    kind text NOT NULL,
    created_by uuid NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT task_links_check CHECK ((from_task_id <> to_task_id)),
    CONSTRAINT task_links_kind_check CHECK ((kind = ANY (ARRAY['blocks'::text, 'relates'::text, 'duplicates'::text])))
);


ALTER TABLE public.task_links OWNER TO taskpro_owner;

--
-- Name: task_types; Type: TABLE; Schema: public; Owner: taskpro_owner
--

CREATE TABLE public.task_types (
    id uuid DEFAULT uuidv7() NOT NULL,
    workspace_id uuid NOT NULL,
    name text NOT NULL,
    icon text NOT NULL,
    color text NOT NULL,
    "position" integer NOT NULL,
    is_default boolean DEFAULT false NOT NULL,
    archived_at timestamp with time zone,
    CONSTRAINT task_types_color_check CHECK ((color = ANY (ARRAY['gray'::text, 'blue'::text, 'cyan'::text, 'green'::text, 'amber'::text, 'red'::text, 'pink'::text, 'violet'::text]))),
    CONSTRAINT task_types_name_check CHECK (((length(name) >= 1) AND (length(name) <= 40)))
);


ALTER TABLE public.task_types OWNER TO taskpro_owner;

--
-- Name: task_watchers; Type: TABLE; Schema: public; Owner: taskpro_owner
--

CREATE TABLE public.task_watchers (
    workspace_id uuid NOT NULL,
    project_id uuid NOT NULL,
    task_id uuid NOT NULL,
    user_id uuid NOT NULL,
    stopped boolean DEFAULT false NOT NULL
);


ALTER TABLE public.task_watchers OWNER TO taskpro_owner;

--
-- Name: tasks; Type: TABLE; Schema: public; Owner: taskpro_owner
--

CREATE TABLE public.tasks (
    id uuid DEFAULT uuidv7() NOT NULL,
    workspace_id uuid NOT NULL,
    project_id uuid NOT NULL,
    number integer NOT NULL,
    type_id uuid NOT NULL,
    status_id uuid NOT NULL,
    parent_id uuid,
    title text NOT NULL,
    description text DEFAULT ''::text NOT NULL,
    priority smallint DEFAULT 0 NOT NULL,
    assignee_id uuid,
    start_date date,
    due_date date,
    rank text NOT NULL COLLATE pg_catalog."C",
    custom jsonb DEFAULT '{}'::jsonb NOT NULL,
    version integer DEFAULT 1 NOT NULL,
    external_author text,
    created_by uuid NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    completed_at timestamp with time zone,
    deleted_at timestamp with time zone,
    deleted_by uuid,
    search tsvector GENERATED ALWAYS AS ((setweight(to_tsvector('simple'::regconfig, title), 'A'::"char") || setweight(to_tsvector('simple'::regconfig, description), 'C'::"char"))) STORED,
    CONSTRAINT tasks_check CHECK (((start_date IS NULL) OR (due_date IS NULL) OR (start_date <= due_date))),
    CONSTRAINT tasks_check1 CHECK ((parent_id IS DISTINCT FROM id)),
    CONSTRAINT tasks_custom_check CHECK ((jsonb_typeof(custom) = 'object'::text)),
    CONSTRAINT tasks_description_check CHECK ((length(description) <= 100000)),
    CONSTRAINT tasks_number_check CHECK ((number > 0)),
    CONSTRAINT tasks_priority_check CHECK (((priority >= 0) AND (priority <= 4))),
    CONSTRAINT tasks_title_check CHECK (((length(title) >= 1) AND (length(title) <= 500)))
);


ALTER TABLE public.tasks OWNER TO taskpro_owner;

--
-- Name: views; Type: TABLE; Schema: public; Owner: taskpro_owner
--

CREATE TABLE public.views (
    id uuid DEFAULT uuidv7() NOT NULL,
    workspace_id uuid NOT NULL,
    project_id uuid,
    owner_id uuid NOT NULL,
    name text NOT NULL,
    layout text NOT NULL,
    query jsonb NOT NULL,
    shared boolean DEFAULT false NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT views_layout_check CHECK ((layout = ANY (ARRAY['list'::text, 'board'::text, 'calendar'::text]))),
    CONSTRAINT views_name_check CHECK (((length(name) >= 1) AND (length(name) <= 80))),
    CONSTRAINT views_query_check CHECK ((jsonb_typeof(query) = 'object'::text))
);


ALTER TABLE public.views OWNER TO taskpro_owner;

--
-- Name: webhook_deliveries; Type: TABLE; Schema: public; Owner: taskpro_owner
--

CREATE TABLE public.webhook_deliveries (
    id uuid DEFAULT uuidv7() NOT NULL,
    workspace_id uuid NOT NULL,
    webhook_id uuid NOT NULL,
    event_seq bigint NOT NULL,
    state text NOT NULL,
    attempts integer DEFAULT 0 NOT NULL,
    response_status integer,
    problem text,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    finished_at timestamp with time zone,
    event_kind text DEFAULT ''::text NOT NULL,
    next_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT webhook_deliveries_state_check CHECK ((state = ANY (ARRAY['waiting'::text, 'sent'::text, 'failed'::text])))
);


ALTER TABLE public.webhook_deliveries OWNER TO taskpro_owner;

--
-- Name: webhooks; Type: TABLE; Schema: public; Owner: taskpro_owner
--

CREATE TABLE public.webhooks (
    id uuid DEFAULT uuidv7() NOT NULL,
    workspace_id uuid NOT NULL,
    project_id uuid,
    url text NOT NULL,
    secret_sealed bytea NOT NULL,
    old_secret_sealed bytea,
    old_secret_until timestamp with time zone,
    event_kinds text[] NOT NULL,
    enabled boolean DEFAULT true NOT NULL,
    failing_since timestamp with time zone,
    created_by uuid NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    turn_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT webhooks_event_kinds_check CHECK ((cardinality(event_kinds) > 0)),
    CONSTRAINT webhooks_url_check CHECK (((url ~ '^https?://'::text) AND (length(url) <= 2000)))
);


ALTER TABLE public.webhooks OWNER TO taskpro_owner;

--
-- Name: workspace_counters; Type: TABLE; Schema: public; Owner: taskpro_owner
--

CREATE TABLE public.workspace_counters (
    workspace_id uuid NOT NULL,
    last_seq bigint DEFAULT 0 NOT NULL
)
WITH (fillfactor='50');


ALTER TABLE public.workspace_counters OWNER TO taskpro_owner;

--
-- Name: workspaces; Type: TABLE; Schema: public; Owner: taskpro_owner
--

CREATE TABLE public.workspaces (
    id uuid DEFAULT uuidv7() NOT NULL,
    name text NOT NULL,
    slug text NOT NULL,
    members_create_projects boolean DEFAULT true NOT NULL,
    members_create_tokens boolean DEFAULT true NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    deleted_at timestamp with time zone,
    CONSTRAINT workspaces_name_check CHECK (((length(name) >= 1) AND (length(name) <= 80))),
    CONSTRAINT workspaces_slug_check CHECK (((slug ~ '^[a-z0-9](-?[a-z0-9])*$'::text) AND ((length(slug) >= 2) AND (length(slug) <= 40))))
);


ALTER TABLE public.workspaces OWNER TO taskpro_owner;

--
-- Name: river_job; Type: TABLE; Schema: river; Owner: taskpro_owner
--

CREATE TABLE river.river_job (
    id bigint NOT NULL,
    state river.river_job_state DEFAULT 'available'::river.river_job_state NOT NULL,
    attempt smallint DEFAULT 0 NOT NULL,
    max_attempts smallint DEFAULT 25 NOT NULL,
    attempted_at timestamp with time zone,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    finalized_at timestamp with time zone,
    scheduled_at timestamp with time zone DEFAULT now() NOT NULL,
    priority smallint DEFAULT 1 NOT NULL,
    args jsonb NOT NULL,
    attempted_by text[],
    errors jsonb[],
    kind text NOT NULL,
    metadata jsonb DEFAULT '{}'::jsonb NOT NULL,
    queue text DEFAULT 'default'::text NOT NULL,
    tags character varying(255)[] DEFAULT '{}'::character varying[] NOT NULL,
    unique_key bytea,
    unique_states bit(8),
    CONSTRAINT finalized_or_finalized_at_null CHECK ((((finalized_at IS NULL) AND (state <> ALL (ARRAY['cancelled'::river.river_job_state, 'completed'::river.river_job_state, 'discarded'::river.river_job_state]))) OR ((finalized_at IS NOT NULL) AND (state = ANY (ARRAY['cancelled'::river.river_job_state, 'completed'::river.river_job_state, 'discarded'::river.river_job_state]))))),
    CONSTRAINT kind_length CHECK (((char_length(kind) > 0) AND (char_length(kind) < 128))),
    CONSTRAINT max_attempts_is_positive CHECK ((max_attempts > 0)),
    CONSTRAINT priority_in_range CHECK (((priority >= 1) AND (priority <= 4))),
    CONSTRAINT queue_length CHECK (((char_length(queue) > 0) AND (char_length(queue) < 128)))
);


ALTER TABLE river.river_job OWNER TO taskpro_owner;

--
-- Name: river_job_id_seq; Type: SEQUENCE; Schema: river; Owner: taskpro_owner
--

CREATE SEQUENCE river.river_job_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;


ALTER SEQUENCE river.river_job_id_seq OWNER TO taskpro_owner;

--
-- Name: river_job_id_seq; Type: SEQUENCE OWNED BY; Schema: river; Owner: taskpro_owner
--

ALTER SEQUENCE river.river_job_id_seq OWNED BY river.river_job.id;


--
-- Name: river_leader; Type: TABLE; Schema: river; Owner: taskpro_owner
--

CREATE UNLOGGED TABLE river.river_leader (
    elected_at timestamp with time zone NOT NULL,
    expires_at timestamp with time zone NOT NULL,
    leader_id text NOT NULL,
    name text DEFAULT 'default'::text NOT NULL,
    CONSTRAINT leader_id_length CHECK (((char_length(leader_id) > 0) AND (char_length(leader_id) < 128))),
    CONSTRAINT name_length CHECK ((name = 'default'::text))
);


ALTER TABLE river.river_leader OWNER TO taskpro_owner;

--
-- Name: river_notification; Type: TABLE; Schema: river; Owner: taskpro_owner
--

CREATE TABLE river.river_notification (
    id bigint NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    payload text NOT NULL,
    topic text NOT NULL,
    CONSTRAINT topic_length CHECK (((length(topic) > 0) AND (length(topic) < 128)))
);


ALTER TABLE river.river_notification OWNER TO taskpro_owner;

--
-- Name: river_notification_id_seq; Type: SEQUENCE; Schema: river; Owner: taskpro_owner
--

CREATE SEQUENCE river.river_notification_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;


ALTER SEQUENCE river.river_notification_id_seq OWNER TO taskpro_owner;

--
-- Name: river_notification_id_seq; Type: SEQUENCE OWNED BY; Schema: river; Owner: taskpro_owner
--

ALTER SEQUENCE river.river_notification_id_seq OWNED BY river.river_notification.id;


--
-- Name: river_queue; Type: TABLE; Schema: river; Owner: taskpro_owner
--

CREATE TABLE river.river_queue (
    name text NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    metadata jsonb DEFAULT '{}'::jsonb NOT NULL,
    paused_at timestamp with time zone,
    updated_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL
);


ALTER TABLE river.river_queue OWNER TO taskpro_owner;

--
-- Name: river_job id; Type: DEFAULT; Schema: river; Owner: taskpro_owner
--

ALTER TABLE ONLY river.river_job ALTER COLUMN id SET DEFAULT nextval('river.river_job_id_seq'::regclass);


--
-- Name: river_notification id; Type: DEFAULT; Schema: river; Owner: taskpro_owner
--

ALTER TABLE ONLY river.river_notification ALTER COLUMN id SET DEFAULT nextval('river.river_notification_id_seq'::regclass);


--
-- Name: api_tokens api_tokens_pkey; Type: CONSTRAINT; Schema: auth; Owner: taskpro_owner
--

ALTER TABLE ONLY auth.api_tokens
    ADD CONSTRAINT api_tokens_pkey PRIMARY KEY (id);


--
-- Name: api_tokens api_tokens_token_hash_key; Type: CONSTRAINT; Schema: auth; Owner: taskpro_owner
--

ALTER TABLE ONLY auth.api_tokens
    ADD CONSTRAINT api_tokens_token_hash_key UNIQUE (token_hash);


--
-- Name: auth_codes auth_codes_pkey; Type: CONSTRAINT; Schema: auth; Owner: taskpro_owner
--

ALTER TABLE ONLY auth.auth_codes
    ADD CONSTRAINT auth_codes_pkey PRIMARY KEY (code_hash);


--
-- Name: devices devices_pkey; Type: CONSTRAINT; Schema: auth; Owner: taskpro_owner
--

ALTER TABLE ONLY auth.devices
    ADD CONSTRAINT devices_pkey PRIMARY KEY (id);


--
-- Name: devices devices_push_handle_key; Type: CONSTRAINT; Schema: auth; Owner: taskpro_owner
--

ALTER TABLE ONLY auth.devices
    ADD CONSTRAINT devices_push_handle_key UNIQUE (push_handle);


--
-- Name: devices devices_read_key_hash_key; Type: CONSTRAINT; Schema: auth; Owner: taskpro_owner
--

ALTER TABLE ONLY auth.devices
    ADD CONSTRAINT devices_read_key_hash_key UNIQUE (read_key_hash);


--
-- Name: email_tokens email_tokens_pkey; Type: CONSTRAINT; Schema: auth; Owner: taskpro_owner
--

ALTER TABLE ONLY auth.email_tokens
    ADD CONSTRAINT email_tokens_pkey PRIMARY KEY (id);


--
-- Name: identity_providers identity_providers_pkey; Type: CONSTRAINT; Schema: auth; Owner: taskpro_owner
--

ALTER TABLE ONLY auth.identity_providers
    ADD CONSTRAINT identity_providers_pkey PRIMARY KEY (id);


--
-- Name: instance_settings instance_settings_pkey; Type: CONSTRAINT; Schema: auth; Owner: taskpro_owner
--

ALTER TABLE ONLY auth.instance_settings
    ADD CONSTRAINT instance_settings_pkey PRIMARY KEY (only_row);


--
-- Name: lost_contents lost_contents_pkey; Type: CONSTRAINT; Schema: auth; Owner: taskpro_owner
--

ALTER TABLE ONLY auth.lost_contents
    ADD CONSTRAINT lost_contents_pkey PRIMARY KEY (storage_key);


--
-- Name: recovery_codes recovery_codes_pkey; Type: CONSTRAINT; Schema: auth; Owner: taskpro_owner
--

ALTER TABLE ONLY auth.recovery_codes
    ADD CONSTRAINT recovery_codes_pkey PRIMARY KEY (user_id, code_hash);


--
-- Name: refresh_tokens refresh_tokens_pkey; Type: CONSTRAINT; Schema: auth; Owner: taskpro_owner
--

ALTER TABLE ONLY auth.refresh_tokens
    ADD CONSTRAINT refresh_tokens_pkey PRIMARY KEY (token_hash);


--
-- Name: retired_keys retired_keys_pkey; Type: CONSTRAINT; Schema: auth; Owner: taskpro_owner
--

ALTER TABLE ONLY auth.retired_keys
    ADD CONSTRAINT retired_keys_pkey PRIMARY KEY (fingerprint);


--
-- Name: security_events security_events_pkey; Type: CONSTRAINT; Schema: auth; Owner: taskpro_owner
--

ALTER TABLE ONLY auth.security_events
    ADD CONSTRAINT security_events_pkey PRIMARY KEY (id);


--
-- Name: sessions sessions_pkey; Type: CONSTRAINT; Schema: auth; Owner: taskpro_owner
--

ALTER TABLE ONLY auth.sessions
    ADD CONSTRAINT sessions_pkey PRIMARY KEY (id);


--
-- Name: sessions sessions_token_hash_key; Type: CONSTRAINT; Schema: auth; Owner: taskpro_owner
--

ALTER TABLE ONLY auth.sessions
    ADD CONSTRAINT sessions_token_hash_key UNIQUE (token_hash);


--
-- Name: throttles throttles_pkey; Type: CONSTRAINT; Schema: auth; Owner: taskpro_owner
--

ALTER TABLE ONLY auth.throttles
    ADD CONSTRAINT throttles_pkey PRIMARY KEY (key);


--
-- Name: totp totp_pkey; Type: CONSTRAINT; Schema: auth; Owner: taskpro_owner
--

ALTER TABLE ONLY auth.totp
    ADD CONSTRAINT totp_pkey PRIMARY KEY (user_id);


--
-- Name: user_identities user_identities_pkey; Type: CONSTRAINT; Schema: auth; Owner: taskpro_owner
--

ALTER TABLE ONLY auth.user_identities
    ADD CONSTRAINT user_identities_pkey PRIMARY KEY (provider_id, subject);


--
-- Name: users users_email_key; Type: CONSTRAINT; Schema: auth; Owner: taskpro_owner
--

ALTER TABLE ONLY auth.users
    ADD CONSTRAINT users_email_key UNIQUE (email);


--
-- Name: users users_pkey; Type: CONSTRAINT; Schema: auth; Owner: taskpro_owner
--

ALTER TABLE ONLY auth.users
    ADD CONSTRAINT users_pkey PRIMARY KEY (id);


--
-- Name: comments comments_pkey; Type: CONSTRAINT; Schema: public; Owner: taskpro_owner
--

ALTER TABLE ONLY public.comments
    ADD CONSTRAINT comments_pkey PRIMARY KEY (id);


--
-- Name: comments comments_task_id_id_key; Type: CONSTRAINT; Schema: public; Owner: taskpro_owner
--

ALTER TABLE ONLY public.comments
    ADD CONSTRAINT comments_task_id_id_key UNIQUE (task_id, id);


--
-- Name: custom_fields custom_fields_pkey; Type: CONSTRAINT; Schema: public; Owner: taskpro_owner
--

ALTER TABLE ONLY public.custom_fields
    ADD CONSTRAINT custom_fields_pkey PRIMARY KEY (id);


--
-- Name: custom_fields custom_fields_workspace_id_id_key; Type: CONSTRAINT; Schema: public; Owner: taskpro_owner
--

ALTER TABLE ONLY public.custom_fields
    ADD CONSTRAINT custom_fields_workspace_id_id_key UNIQUE (workspace_id, id);


--
-- Name: events events_pkey; Type: CONSTRAINT; Schema: public; Owner: taskpro_owner
--

ALTER TABLE ONLY public.events
    ADD CONSTRAINT events_pkey PRIMARY KEY (workspace_id, seq);


--
-- Name: exports exports_pkey; Type: CONSTRAINT; Schema: public; Owner: taskpro_owner
--

ALTER TABLE ONLY public.exports
    ADD CONSTRAINT exports_pkey PRIMARY KEY (id);


--
-- Name: files files_pkey; Type: CONSTRAINT; Schema: public; Owner: taskpro_owner
--

ALTER TABLE ONLY public.files
    ADD CONSTRAINT files_pkey PRIMARY KEY (id);


--
-- Name: files files_storage_key_key; Type: CONSTRAINT; Schema: public; Owner: taskpro_owner
--

ALTER TABLE ONLY public.files
    ADD CONSTRAINT files_storage_key_key UNIQUE (storage_key);


--
-- Name: goose_db_version goose_db_version_pkey; Type: CONSTRAINT; Schema: public; Owner: taskpro_owner
--

ALTER TABLE ONLY public.goose_db_version
    ADD CONSTRAINT goose_db_version_pkey PRIMARY KEY (id);


--
-- Name: idempotency_keys idempotency_keys_pkey; Type: CONSTRAINT; Schema: public; Owner: taskpro_owner
--

ALTER TABLE ONLY public.idempotency_keys
    ADD CONSTRAINT idempotency_keys_pkey PRIMARY KEY (user_id, key);


--
-- Name: import_items import_items_pkey; Type: CONSTRAINT; Schema: public; Owner: taskpro_owner
--

ALTER TABLE ONLY public.import_items
    ADD CONSTRAINT import_items_pkey PRIMARY KEY (import_id, kind, source_id);


--
-- Name: imports imports_pkey; Type: CONSTRAINT; Schema: public; Owner: taskpro_owner
--

ALTER TABLE ONLY public.imports
    ADD CONSTRAINT imports_pkey PRIMARY KEY (id);


--
-- Name: imports imports_workspace_id_id_key; Type: CONSTRAINT; Schema: public; Owner: taskpro_owner
--

ALTER TABLE ONLY public.imports
    ADD CONSTRAINT imports_workspace_id_id_key UNIQUE (workspace_id, id);


--
-- Name: invitations invitations_pkey; Type: CONSTRAINT; Schema: public; Owner: taskpro_owner
--

ALTER TABLE ONLY public.invitations
    ADD CONSTRAINT invitations_pkey PRIMARY KEY (id);


--
-- Name: labels labels_pkey; Type: CONSTRAINT; Schema: public; Owner: taskpro_owner
--

ALTER TABLE ONLY public.labels
    ADD CONSTRAINT labels_pkey PRIMARY KEY (id);


--
-- Name: labels labels_workspace_id_id_key; Type: CONSTRAINT; Schema: public; Owner: taskpro_owner
--

ALTER TABLE ONLY public.labels
    ADD CONSTRAINT labels_workspace_id_id_key UNIQUE (workspace_id, id);


--
-- Name: notification_settings notification_settings_pkey; Type: CONSTRAINT; Schema: public; Owner: taskpro_owner
--

ALTER TABLE ONLY public.notification_settings
    ADD CONSTRAINT notification_settings_pkey PRIMARY KEY (workspace_id, user_id);


--
-- Name: notifications notifications_pkey; Type: CONSTRAINT; Schema: public; Owner: taskpro_owner
--

ALTER TABLE ONLY public.notifications
    ADD CONSTRAINT notifications_pkey PRIMARY KEY (id);


--
-- Name: notifications notifications_user_id_dedupe_key_key; Type: CONSTRAINT; Schema: public; Owner: taskpro_owner
--

ALTER TABLE ONLY public.notifications
    ADD CONSTRAINT notifications_user_id_dedupe_key_key UNIQUE (user_id, dedupe_key);


--
-- Name: project_fields project_fields_pkey; Type: CONSTRAINT; Schema: public; Owner: taskpro_owner
--

ALTER TABLE ONLY public.project_fields
    ADD CONSTRAINT project_fields_pkey PRIMARY KEY (project_id, field_id);


--
-- Name: project_members project_members_pkey; Type: CONSTRAINT; Schema: public; Owner: taskpro_owner
--

ALTER TABLE ONLY public.project_members
    ADD CONSTRAINT project_members_pkey PRIMARY KEY (project_id, user_id);


--
-- Name: projects projects_pkey; Type: CONSTRAINT; Schema: public; Owner: taskpro_owner
--

ALTER TABLE ONLY public.projects
    ADD CONSTRAINT projects_pkey PRIMARY KEY (id);


--
-- Name: projects projects_workspace_id_id_key; Type: CONSTRAINT; Schema: public; Owner: taskpro_owner
--

ALTER TABLE ONLY public.projects
    ADD CONSTRAINT projects_workspace_id_id_key UNIQUE (workspace_id, id);


--
-- Name: projects projects_workspace_id_key_key; Type: CONSTRAINT; Schema: public; Owner: taskpro_owner
--

ALTER TABLE ONLY public.projects
    ADD CONSTRAINT projects_workspace_id_key_key UNIQUE (workspace_id, key);


--
-- Name: roles roles_pkey; Type: CONSTRAINT; Schema: public; Owner: taskpro_owner
--

ALTER TABLE ONLY public.roles
    ADD CONSTRAINT roles_pkey PRIMARY KEY (id);


--
-- Name: roles roles_workspace_id_id_key; Type: CONSTRAINT; Schema: public; Owner: taskpro_owner
--

ALTER TABLE ONLY public.roles
    ADD CONSTRAINT roles_workspace_id_id_key UNIQUE (workspace_id, id);


--
-- Name: statuses statuses_pkey; Type: CONSTRAINT; Schema: public; Owner: taskpro_owner
--

ALTER TABLE ONLY public.statuses
    ADD CONSTRAINT statuses_pkey PRIMARY KEY (id);


--
-- Name: statuses statuses_project_id_id_key; Type: CONSTRAINT; Schema: public; Owner: taskpro_owner
--

ALTER TABLE ONLY public.statuses
    ADD CONSTRAINT statuses_project_id_id_key UNIQUE (project_id, id);


--
-- Name: task_aliases task_aliases_pkey; Type: CONSTRAINT; Schema: public; Owner: taskpro_owner
--

ALTER TABLE ONLY public.task_aliases
    ADD CONSTRAINT task_aliases_pkey PRIMARY KEY (workspace_id, alias);


--
-- Name: task_labels task_labels_pkey; Type: CONSTRAINT; Schema: public; Owner: taskpro_owner
--

ALTER TABLE ONLY public.task_labels
    ADD CONSTRAINT task_labels_pkey PRIMARY KEY (task_id, label_id);


--
-- Name: task_links task_links_pkey; Type: CONSTRAINT; Schema: public; Owner: taskpro_owner
--

ALTER TABLE ONLY public.task_links
    ADD CONSTRAINT task_links_pkey PRIMARY KEY (id);


--
-- Name: task_types task_types_pkey; Type: CONSTRAINT; Schema: public; Owner: taskpro_owner
--

ALTER TABLE ONLY public.task_types
    ADD CONSTRAINT task_types_pkey PRIMARY KEY (id);


--
-- Name: task_types task_types_workspace_id_id_key; Type: CONSTRAINT; Schema: public; Owner: taskpro_owner
--

ALTER TABLE ONLY public.task_types
    ADD CONSTRAINT task_types_workspace_id_id_key UNIQUE (workspace_id, id);


--
-- Name: task_watchers task_watchers_pkey; Type: CONSTRAINT; Schema: public; Owner: taskpro_owner
--

ALTER TABLE ONLY public.task_watchers
    ADD CONSTRAINT task_watchers_pkey PRIMARY KEY (task_id, user_id);


--
-- Name: tasks tasks_pkey; Type: CONSTRAINT; Schema: public; Owner: taskpro_owner
--

ALTER TABLE ONLY public.tasks
    ADD CONSTRAINT tasks_pkey PRIMARY KEY (id);


--
-- Name: tasks tasks_project_id_id_key; Type: CONSTRAINT; Schema: public; Owner: taskpro_owner
--

ALTER TABLE ONLY public.tasks
    ADD CONSTRAINT tasks_project_id_id_key UNIQUE (project_id, id);


--
-- Name: tasks tasks_project_id_number_key; Type: CONSTRAINT; Schema: public; Owner: taskpro_owner
--

ALTER TABLE ONLY public.tasks
    ADD CONSTRAINT tasks_project_id_number_key UNIQUE (project_id, number);


--
-- Name: views views_pkey; Type: CONSTRAINT; Schema: public; Owner: taskpro_owner
--

ALTER TABLE ONLY public.views
    ADD CONSTRAINT views_pkey PRIMARY KEY (id);


--
-- Name: webhook_deliveries webhook_deliveries_pkey; Type: CONSTRAINT; Schema: public; Owner: taskpro_owner
--

ALTER TABLE ONLY public.webhook_deliveries
    ADD CONSTRAINT webhook_deliveries_pkey PRIMARY KEY (id);


--
-- Name: webhook_deliveries webhook_deliveries_webhook_id_event_seq_key; Type: CONSTRAINT; Schema: public; Owner: taskpro_owner
--

ALTER TABLE ONLY public.webhook_deliveries
    ADD CONSTRAINT webhook_deliveries_webhook_id_event_seq_key UNIQUE (webhook_id, event_seq);


--
-- Name: webhooks webhooks_pkey; Type: CONSTRAINT; Schema: public; Owner: taskpro_owner
--

ALTER TABLE ONLY public.webhooks
    ADD CONSTRAINT webhooks_pkey PRIMARY KEY (id);


--
-- Name: webhooks webhooks_workspace_id_id_key; Type: CONSTRAINT; Schema: public; Owner: taskpro_owner
--

ALTER TABLE ONLY public.webhooks
    ADD CONSTRAINT webhooks_workspace_id_id_key UNIQUE (workspace_id, id);


--
-- Name: workspace_counters workspace_counters_pkey; Type: CONSTRAINT; Schema: public; Owner: taskpro_owner
--

ALTER TABLE ONLY public.workspace_counters
    ADD CONSTRAINT workspace_counters_pkey PRIMARY KEY (workspace_id);


--
-- Name: workspace_members workspace_members_pkey; Type: CONSTRAINT; Schema: public; Owner: taskpro_owner
--

ALTER TABLE ONLY public.workspace_members
    ADD CONSTRAINT workspace_members_pkey PRIMARY KEY (workspace_id, user_id);


--
-- Name: workspaces workspaces_pkey; Type: CONSTRAINT; Schema: public; Owner: taskpro_owner
--

ALTER TABLE ONLY public.workspaces
    ADD CONSTRAINT workspaces_pkey PRIMARY KEY (id);


--
-- Name: workspaces workspaces_slug_key; Type: CONSTRAINT; Schema: public; Owner: taskpro_owner
--

ALTER TABLE ONLY public.workspaces
    ADD CONSTRAINT workspaces_slug_key UNIQUE (slug);


--
-- Name: river_job river_job_pkey; Type: CONSTRAINT; Schema: river; Owner: taskpro_owner
--

ALTER TABLE ONLY river.river_job
    ADD CONSTRAINT river_job_pkey PRIMARY KEY (id);


--
-- Name: river_leader river_leader_pkey; Type: CONSTRAINT; Schema: river; Owner: taskpro_owner
--

ALTER TABLE ONLY river.river_leader
    ADD CONSTRAINT river_leader_pkey PRIMARY KEY (name);


--
-- Name: river_notification river_notification_pkey; Type: CONSTRAINT; Schema: river; Owner: taskpro_owner
--

ALTER TABLE ONLY river.river_notification
    ADD CONSTRAINT river_notification_pkey PRIMARY KEY (id);


--
-- Name: river_queue river_queue_pkey; Type: CONSTRAINT; Schema: river; Owner: taskpro_owner
--

ALTER TABLE ONLY river.river_queue
    ADD CONSTRAINT river_queue_pkey PRIMARY KEY (name);


--
-- Name: api_tokens_user; Type: INDEX; Schema: auth; Owner: taskpro_owner
--

CREATE INDEX api_tokens_user ON auth.api_tokens USING btree (user_id);


--
-- Name: devices_user; Type: INDEX; Schema: auth; Owner: taskpro_owner
--

CREATE INDEX devices_user ON auth.devices USING btree (user_id);


--
-- Name: refresh_tokens_session; Type: INDEX; Schema: auth; Owner: taskpro_owner
--

CREATE INDEX refresh_tokens_session ON auth.refresh_tokens USING btree (session_id);


--
-- Name: security_events_user; Type: INDEX; Schema: auth; Owner: taskpro_owner
--

CREATE INDEX security_events_user ON auth.security_events USING btree (user_id, id DESC);


--
-- Name: sessions_user; Type: INDEX; Schema: auth; Owner: taskpro_owner
--

CREATE INDEX sessions_user ON auth.sessions USING btree (user_id) WHERE (ended_at IS NULL);


--
-- Name: user_identities_user; Type: INDEX; Schema: auth; Owner: taskpro_owner
--

CREATE INDEX user_identities_user ON auth.user_identities USING btree (user_id);


--
-- Name: comments_people; Type: INDEX; Schema: public; Owner: taskpro_owner
--

CREATE INDEX comments_people ON public.comments USING btree (project_id, author_id);


--
-- Name: comments_search; Type: INDEX; Schema: public; Owner: taskpro_owner
--

CREATE INDEX comments_search ON public.comments USING gin (search);


--
-- Name: custom_fields_name; Type: INDEX; Schema: public; Owner: taskpro_owner
--

CREATE UNIQUE INDEX custom_fields_name ON public.custom_fields USING btree (workspace_id, lower(name)) WHERE (archived_at IS NULL);


--
-- Name: events_audit; Type: INDEX; Schema: public; Owner: taskpro_owner
--

CREATE INDEX events_audit ON public.events USING btree (workspace_id, seq DESC) WHERE is_audit;


--
-- Name: events_project; Type: INDEX; Schema: public; Owner: taskpro_owner
--

CREATE INDEX events_project ON public.events USING btree (project_id, seq) WHERE (project_id IS NOT NULL);


--
-- Name: events_task; Type: INDEX; Schema: public; Owner: taskpro_owner
--

CREATE INDEX events_task ON public.events USING btree (task_id, seq) WHERE (task_id IS NOT NULL);


--
-- Name: exports_running; Type: INDEX; Schema: public; Owner: taskpro_owner
--

CREATE INDEX exports_running ON public.exports USING btree (beat_at) WHERE (state = 'running'::text);


--
-- Name: files_comment; Type: INDEX; Schema: public; Owner: taskpro_owner
--

CREATE INDEX files_comment ON public.files USING btree (comment_id) WHERE (comment_id IS NOT NULL);


--
-- Name: files_deleted; Type: INDEX; Schema: public; Owner: taskpro_owner
--

CREATE INDEX files_deleted ON public.files USING btree (deleted_at) WHERE (deleted_at IS NOT NULL);


--
-- Name: files_loose; Type: INDEX; Schema: public; Owner: taskpro_owner
--

CREATE INDEX files_loose ON public.files USING btree (created_at) WHERE (task_id IS NULL);


--
-- Name: files_task; Type: INDEX; Schema: public; Owner: taskpro_owner
--

CREATE INDEX files_task ON public.files USING btree (task_id) WHERE (task_id IS NOT NULL);


--
-- Name: idempotency_keys_made; Type: INDEX; Schema: public; Owner: taskpro_owner
--

CREATE INDEX idempotency_keys_made ON public.idempotency_keys USING btree (user_id, ((response_body #>> '{Body,id}'::text[])));


--
-- Name: idempotency_keys_old; Type: INDEX; Schema: public; Owner: taskpro_owner
--

CREATE INDEX idempotency_keys_old ON public.idempotency_keys USING btree (created_at);


--
-- Name: imports_running; Type: INDEX; Schema: public; Owner: taskpro_owner
--

CREATE INDEX imports_running ON public.imports USING btree (beat_at) WHERE (state = 'running'::text);


--
-- Name: invitations_open; Type: INDEX; Schema: public; Owner: taskpro_owner
--

CREATE UNIQUE INDEX invitations_open ON public.invitations USING btree (workspace_id, email) WHERE ((accepted_at IS NULL) AND (cancelled_at IS NULL));


--
-- Name: labels_name; Type: INDEX; Schema: public; Owner: taskpro_owner
--

CREATE UNIQUE INDEX labels_name ON public.labels USING btree (workspace_id, lower(name));


--
-- Name: notifications_inbox; Type: INDEX; Schema: public; Owner: taskpro_owner
--

CREATE INDEX notifications_inbox ON public.notifications USING btree (workspace_id, user_id, id DESC);


--
-- Name: notifications_mail; Type: INDEX; Schema: public; Owner: taskpro_owner
--

CREATE INDEX notifications_mail ON public.notifications USING btree (created_at) WHERE ((read_at IS NULL) AND (emailed_at IS NULL));


--
-- Name: notifications_task; Type: INDEX; Schema: public; Owner: taskpro_owner
--

CREATE INDEX notifications_task ON public.notifications USING btree (task_id) WHERE (task_id IS NOT NULL);


--
-- Name: notifications_unread; Type: INDEX; Schema: public; Owner: taskpro_owner
--

CREATE INDEX notifications_unread ON public.notifications USING btree (workspace_id, user_id) WHERE (read_at IS NULL);


--
-- Name: project_members_user; Type: INDEX; Schema: public; Owner: taskpro_owner
--

CREATE INDEX project_members_user ON public.project_members USING btree (workspace_id, user_id);


--
-- Name: roles_name; Type: INDEX; Schema: public; Owner: taskpro_owner
--

CREATE UNIQUE INDEX roles_name ON public.roles USING btree (workspace_id, scope, lower(name));


--
-- Name: statuses_name; Type: INDEX; Schema: public; Owner: taskpro_owner
--

CREATE UNIQUE INDEX statuses_name ON public.statuses USING btree (project_id, lower(name));


--
-- Name: task_aliases_task; Type: INDEX; Schema: public; Owner: taskpro_owner
--

CREATE INDEX task_aliases_task ON public.task_aliases USING btree (task_id);


--
-- Name: task_labels_label; Type: INDEX; Schema: public; Owner: taskpro_owner
--

CREATE INDEX task_labels_label ON public.task_labels USING btree (label_id, task_id);


--
-- Name: task_links_from; Type: INDEX; Schema: public; Owner: taskpro_owner
--

CREATE INDEX task_links_from ON public.task_links USING btree (from_task_id);


--
-- Name: task_links_once; Type: INDEX; Schema: public; Owner: taskpro_owner
--

CREATE UNIQUE INDEX task_links_once ON public.task_links USING btree (LEAST(from_task_id, to_task_id), GREATEST(from_task_id, to_task_id), kind);


--
-- Name: task_links_to; Type: INDEX; Schema: public; Owner: taskpro_owner
--

CREATE INDEX task_links_to ON public.task_links USING btree (to_task_id);


--
-- Name: task_types_default; Type: INDEX; Schema: public; Owner: taskpro_owner
--

CREATE UNIQUE INDEX task_types_default ON public.task_types USING btree (workspace_id) WHERE is_default;


--
-- Name: task_types_name; Type: INDEX; Schema: public; Owner: taskpro_owner
--

CREATE UNIQUE INDEX task_types_name ON public.task_types USING btree (workspace_id, lower(name)) WHERE (archived_at IS NULL);


--
-- Name: tasks_bin; Type: INDEX; Schema: public; Owner: taskpro_owner
--

CREATE INDEX tasks_bin ON public.tasks USING btree (deleted_at) WHERE (deleted_at IS NOT NULL);


--
-- Name: tasks_board; Type: INDEX; Schema: public; Owner: taskpro_owner
--

CREATE INDEX tasks_board ON public.tasks USING btree (project_id, status_id, rank, id) WHERE (deleted_at IS NULL);


--
-- Name: tasks_due; Type: INDEX; Schema: public; Owner: taskpro_owner
--

CREATE INDEX tasks_due ON public.tasks USING btree (project_id, due_date, id) WHERE ((deleted_at IS NULL) AND (completed_at IS NULL));


--
-- Name: tasks_mine; Type: INDEX; Schema: public; Owner: taskpro_owner
--

CREATE INDEX tasks_mine ON public.tasks USING btree (workspace_id, assignee_id, due_date, id) WHERE ((deleted_at IS NULL) AND (completed_at IS NULL));


--
-- Name: tasks_order; Type: INDEX; Schema: public; Owner: taskpro_owner
--

CREATE INDEX tasks_order ON public.tasks USING btree (project_id, rank, id) WHERE (deleted_at IS NULL);


--
-- Name: tasks_parent; Type: INDEX; Schema: public; Owner: taskpro_owner
--

CREATE INDEX tasks_parent ON public.tasks USING btree (project_id, parent_id) WHERE (parent_id IS NOT NULL);


--
-- Name: tasks_people; Type: INDEX; Schema: public; Owner: taskpro_owner
--

CREATE INDEX tasks_people ON public.tasks USING btree (project_id, created_by, assignee_id);


--
-- Name: tasks_recent; Type: INDEX; Schema: public; Owner: taskpro_owner
--

CREATE INDEX tasks_recent ON public.tasks USING btree (workspace_id, updated_at DESC, id) WHERE (deleted_at IS NULL);


--
-- Name: tasks_search; Type: INDEX; Schema: public; Owner: taskpro_owner
--

CREATE INDEX tasks_search ON public.tasks USING gin (search);


--
-- Name: tasks_updated; Type: INDEX; Schema: public; Owner: taskpro_owner
--

CREATE INDEX tasks_updated ON public.tasks USING btree (project_id, updated_at DESC, id);


--
-- Name: views_workspace; Type: INDEX; Schema: public; Owner: taskpro_owner
--

CREATE INDEX views_workspace ON public.views USING btree (workspace_id, project_id);


--
-- Name: webhook_deliveries_due; Type: INDEX; Schema: public; Owner: taskpro_owner
--

CREATE INDEX webhook_deliveries_due ON public.webhook_deliveries USING btree (webhook_id, next_at) WHERE (state = 'waiting'::text);


--
-- Name: webhook_deliveries_newest; Type: INDEX; Schema: public; Owner: taskpro_owner
--

CREATE INDEX webhook_deliveries_newest ON public.webhook_deliveries USING btree (webhook_id, created_at DESC);


--
-- Name: workspace_members_user; Type: INDEX; Schema: public; Owner: taskpro_owner
--

CREATE INDEX workspace_members_user ON public.workspace_members USING btree (user_id) WHERE (removed_at IS NULL);


--
-- Name: river_job_args_index; Type: INDEX; Schema: river; Owner: taskpro_owner
--

CREATE INDEX river_job_args_index ON river.river_job USING gin (args);


--
-- Name: river_job_kind; Type: INDEX; Schema: river; Owner: taskpro_owner
--

CREATE INDEX river_job_kind ON river.river_job USING btree (kind);


--
-- Name: river_job_metadata_index; Type: INDEX; Schema: river; Owner: taskpro_owner
--

CREATE INDEX river_job_metadata_index ON river.river_job USING gin (metadata);


--
-- Name: river_job_prioritized_fetching_index; Type: INDEX; Schema: river; Owner: taskpro_owner
--

CREATE INDEX river_job_prioritized_fetching_index ON river.river_job USING btree (state, queue, priority, scheduled_at, id);


--
-- Name: river_job_state_and_finalized_at_index; Type: INDEX; Schema: river; Owner: taskpro_owner
--

CREATE INDEX river_job_state_and_finalized_at_index ON river.river_job USING btree (state, finalized_at) WHERE (finalized_at IS NOT NULL);


--
-- Name: river_job_unique_idx; Type: INDEX; Schema: river; Owner: taskpro_owner
--

CREATE UNIQUE INDEX river_job_unique_idx ON river.river_job USING btree (unique_key) WHERE ((unique_key IS NOT NULL) AND (unique_states IS NOT NULL) AND river.river_job_state_in_bitmask(unique_states, state));


--
-- Name: river_notification_created_at_idx; Type: INDEX; Schema: river; Owner: taskpro_owner
--

CREATE INDEX river_notification_created_at_idx ON river.river_notification USING btree (created_at);


--
-- Name: river_notification_topic_id_idx; Type: INDEX; Schema: river; Owner: taskpro_owner
--

CREATE INDEX river_notification_topic_id_idx ON river.river_notification USING btree (topic, id);


--
-- Name: statuses category_changed; Type: TRIGGER; Schema: public; Owner: taskpro_owner
--

CREATE TRIGGER category_changed AFTER UPDATE OF category ON public.statuses FOR EACH ROW WHEN ((new.category <> old.category)) EXECUTE FUNCTION app.category_changed();


--
-- Name: comments comment_edited; Type: TRIGGER; Schema: public; Owner: taskpro_owner
--

CREATE TRIGGER comment_edited BEFORE UPDATE ON public.comments FOR EACH ROW WHEN ((new.body IS DISTINCT FROM old.body)) EXECUTE FUNCTION app.comment_edited();


--
-- Name: files deletion_time; Type: TRIGGER; Schema: public; Owner: taskpro_owner
--

CREATE TRIGGER deletion_time BEFORE UPDATE ON public.files FOR EACH ROW WHEN ((new.deleted_at IS DISTINCT FROM old.deleted_at)) EXECUTE FUNCTION app.deletion_time();


--
-- Name: projects deletion_time; Type: TRIGGER; Schema: public; Owner: taskpro_owner
--

CREATE TRIGGER deletion_time BEFORE UPDATE ON public.projects FOR EACH ROW WHEN ((new.deleted_at IS DISTINCT FROM old.deleted_at)) EXECUTE FUNCTION app.deletion_time();


--
-- Name: tasks deletion_time; Type: TRIGGER; Schema: public; Owner: taskpro_owner
--

CREATE TRIGGER deletion_time BEFORE UPDATE ON public.tasks FOR EACH ROW WHEN (((new.deleted_at IS DISTINCT FROM old.deleted_at) OR (new.deleted_by IS DISTINCT FROM old.deleted_by))) EXECUTE FUNCTION app.deletion_time();


--
-- Name: workspaces deletion_time; Type: TRIGGER; Schema: public; Owner: taskpro_owner
--

CREATE TRIGGER deletion_time BEFORE UPDATE ON public.workspaces FOR EACH ROW WHEN ((new.deleted_at IS DISTINCT FROM old.deleted_at)) EXECUTE FUNCTION app.deletion_time();


--
-- Name: comments forget_comment; Type: TRIGGER; Schema: public; Owner: taskpro_owner
--

CREATE TRIGGER forget_comment AFTER DELETE OR UPDATE OF body ON public.comments FOR EACH ROW EXECUTE FUNCTION app.forget_comment();


--
-- Name: tasks forget_task; Type: TRIGGER; Schema: public; Owner: taskpro_owner
--

CREATE TRIGGER forget_task AFTER DELETE ON public.tasks FOR EACH ROW EXECUTE FUNCTION app.forget_task();


--
-- Name: projects guard_access; Type: TRIGGER; Schema: public; Owner: taskpro_owner
--

CREATE TRIGGER guard_access BEFORE UPDATE ON public.projects FOR EACH ROW WHEN (((new.visibility IS DISTINCT FROM old.visibility) OR (new.default_role IS DISTINCT FROM old.default_role))) EXECUTE FUNCTION app.guard_change('project.members');


--
-- Name: projects guard_archived; Type: TRIGGER; Schema: public; Owner: taskpro_owner
--

CREATE TRIGGER guard_archived BEFORE UPDATE ON public.projects FOR EACH ROW WHEN ((old.archived_at IS NOT NULL)) EXECUTE FUNCTION app.guard_archived();


--
-- Name: projects guard_delete; Type: TRIGGER; Schema: public; Owner: taskpro_owner
--

CREATE TRIGGER guard_delete BEFORE UPDATE ON public.projects FOR EACH ROW WHEN ((new.deleted_at IS DISTINCT FROM old.deleted_at)) EXECUTE FUNCTION app.guard_change('project.delete');


--
-- Name: workspaces guard_delete; Type: TRIGGER; Schema: public; Owner: taskpro_owner
--

CREATE TRIGGER guard_delete BEFORE UPDATE ON public.workspaces FOR EACH ROW WHEN ((new.deleted_at IS DISTINCT FROM old.deleted_at)) EXECUTE FUNCTION app.guard_change('workspace.delete');


--
-- Name: roles guard_role; Type: TRIGGER; Schema: public; Owner: taskpro_owner
--

CREATE TRIGGER guard_role BEFORE UPDATE ON public.roles FOR EACH ROW WHEN (((new.scope = 'project'::text) AND (new.permissions IS DISTINCT FROM old.permissions))) EXECUTE FUNCTION app.guard_role();


--
-- Name: projects guard_settings; Type: TRIGGER; Schema: public; Owner: taskpro_owner
--

CREATE TRIGGER guard_settings BEFORE UPDATE ON public.projects FOR EACH ROW WHEN ((((new.name IS DISTINCT FROM old.name) OR (new.description IS DISTINCT FROM old.description)) OR (new.archived_at IS DISTINCT FROM old.archived_at))) EXECUTE FUNCTION app.guard_change('project.manage');


--
-- Name: tasks guard_tasks; Type: TRIGGER; Schema: public; Owner: taskpro_owner
--

CREATE TRIGGER guard_tasks AFTER UPDATE ON public.tasks REFERENCING OLD TABLE AS was NEW TABLE AS becomes FOR EACH STATEMENT EXECUTE FUNCTION app.guard_tasks();


--
-- Name: workspace_members member_after_change; Type: TRIGGER; Schema: public; Owner: taskpro_owner
--

CREATE TRIGGER member_after_change AFTER UPDATE ON public.workspace_members FOR EACH ROW EXECUTE FUNCTION app.member_after_change();


--
-- Name: workspace_members member_gives_role_back; Type: TRIGGER; Schema: public; Owner: taskpro_owner
--

CREATE TRIGGER member_gives_role_back BEFORE UPDATE ON public.workspace_members FOR EACH ROW WHEN (((new.removed_at IS NOT NULL) AND (new.role_id IS NOT NULL))) EXECUTE FUNCTION app.give_role_back();


--
-- Name: project_members project_member_after_change; Type: TRIGGER; Schema: public; Owner: taskpro_owner
--

CREATE TRIGGER project_member_after_change AFTER DELETE OR UPDATE ON public.project_members FOR EACH ROW EXECUTE FUNCTION app.project_member_after_change();


--
-- Name: roles role_after_change; Type: TRIGGER; Schema: public; Owner: taskpro_owner
--

CREATE TRIGGER role_after_change AFTER UPDATE ON public.roles FOR EACH ROW WHEN ((NOT (old.permissions <@ new.permissions))) EXECUTE FUNCTION app.role_after_change();


--
-- Name: tasks task_before_write; Type: TRIGGER; Schema: public; Owner: taskpro_owner
--

CREATE TRIGGER task_before_write BEFORE INSERT OR UPDATE ON public.tasks FOR EACH ROW EXECUTE FUNCTION app.task_before_write();


--
-- Name: api_tokens api_tokens_user_id_fkey; Type: FK CONSTRAINT; Schema: auth; Owner: taskpro_owner
--

ALTER TABLE ONLY auth.api_tokens
    ADD CONSTRAINT api_tokens_user_id_fkey FOREIGN KEY (user_id) REFERENCES auth.users(id) ON DELETE CASCADE;


--
-- Name: api_tokens api_tokens_workspace_id_fkey; Type: FK CONSTRAINT; Schema: auth; Owner: taskpro_owner
--

ALTER TABLE ONLY auth.api_tokens
    ADD CONSTRAINT api_tokens_workspace_id_fkey FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: auth_codes auth_codes_user_id_fkey; Type: FK CONSTRAINT; Schema: auth; Owner: taskpro_owner
--

ALTER TABLE ONLY auth.auth_codes
    ADD CONSTRAINT auth_codes_user_id_fkey FOREIGN KEY (user_id) REFERENCES auth.users(id) ON DELETE CASCADE;


--
-- Name: devices devices_session_id_fkey; Type: FK CONSTRAINT; Schema: auth; Owner: taskpro_owner
--

ALTER TABLE ONLY auth.devices
    ADD CONSTRAINT devices_session_id_fkey FOREIGN KEY (session_id) REFERENCES auth.sessions(id) ON DELETE CASCADE;


--
-- Name: devices devices_user_id_fkey; Type: FK CONSTRAINT; Schema: auth; Owner: taskpro_owner
--

ALTER TABLE ONLY auth.devices
    ADD CONSTRAINT devices_user_id_fkey FOREIGN KEY (user_id) REFERENCES auth.users(id) ON DELETE CASCADE;


--
-- Name: email_tokens email_tokens_user_id_fkey; Type: FK CONSTRAINT; Schema: auth; Owner: taskpro_owner
--

ALTER TABLE ONLY auth.email_tokens
    ADD CONSTRAINT email_tokens_user_id_fkey FOREIGN KEY (user_id) REFERENCES auth.users(id) ON DELETE CASCADE;


--
-- Name: identity_providers identity_providers_default_workspace_id_fkey; Type: FK CONSTRAINT; Schema: auth; Owner: taskpro_owner
--

ALTER TABLE ONLY auth.identity_providers
    ADD CONSTRAINT identity_providers_default_workspace_id_fkey FOREIGN KEY (default_workspace_id) REFERENCES public.workspaces(id) ON DELETE SET NULL;


--
-- Name: recovery_codes recovery_codes_user_id_fkey; Type: FK CONSTRAINT; Schema: auth; Owner: taskpro_owner
--

ALTER TABLE ONLY auth.recovery_codes
    ADD CONSTRAINT recovery_codes_user_id_fkey FOREIGN KEY (user_id) REFERENCES auth.users(id) ON DELETE CASCADE;


--
-- Name: refresh_tokens refresh_tokens_session_id_fkey; Type: FK CONSTRAINT; Schema: auth; Owner: taskpro_owner
--

ALTER TABLE ONLY auth.refresh_tokens
    ADD CONSTRAINT refresh_tokens_session_id_fkey FOREIGN KEY (session_id) REFERENCES auth.sessions(id) ON DELETE CASCADE;


--
-- Name: security_events security_events_actor_id_fkey; Type: FK CONSTRAINT; Schema: auth; Owner: taskpro_owner
--

ALTER TABLE ONLY auth.security_events
    ADD CONSTRAINT security_events_actor_id_fkey FOREIGN KEY (actor_id) REFERENCES auth.users(id) ON DELETE SET NULL;


--
-- Name: security_events security_events_user_id_fkey; Type: FK CONSTRAINT; Schema: auth; Owner: taskpro_owner
--

ALTER TABLE ONLY auth.security_events
    ADD CONSTRAINT security_events_user_id_fkey FOREIGN KEY (user_id) REFERENCES auth.users(id) ON DELETE SET NULL;


--
-- Name: sessions sessions_user_id_fkey; Type: FK CONSTRAINT; Schema: auth; Owner: taskpro_owner
--

ALTER TABLE ONLY auth.sessions
    ADD CONSTRAINT sessions_user_id_fkey FOREIGN KEY (user_id) REFERENCES auth.users(id) ON DELETE CASCADE;


--
-- Name: totp totp_user_id_fkey; Type: FK CONSTRAINT; Schema: auth; Owner: taskpro_owner
--

ALTER TABLE ONLY auth.totp
    ADD CONSTRAINT totp_user_id_fkey FOREIGN KEY (user_id) REFERENCES auth.users(id) ON DELETE CASCADE;


--
-- Name: user_identities user_identities_provider_id_fkey; Type: FK CONSTRAINT; Schema: auth; Owner: taskpro_owner
--

ALTER TABLE ONLY auth.user_identities
    ADD CONSTRAINT user_identities_provider_id_fkey FOREIGN KEY (provider_id) REFERENCES auth.identity_providers(id) ON DELETE CASCADE;


--
-- Name: user_identities user_identities_user_id_fkey; Type: FK CONSTRAINT; Schema: auth; Owner: taskpro_owner
--

ALTER TABLE ONLY auth.user_identities
    ADD CONSTRAINT user_identities_user_id_fkey FOREIGN KEY (user_id) REFERENCES auth.users(id) ON DELETE CASCADE;


--
-- Name: comments comments_project_id_task_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: taskpro_owner
--

ALTER TABLE ONLY public.comments
    ADD CONSTRAINT comments_project_id_task_id_fkey FOREIGN KEY (project_id, task_id) REFERENCES public.tasks(project_id, id) ON UPDATE CASCADE ON DELETE CASCADE;


--
-- Name: comments comments_workspace_id_author_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: taskpro_owner
--

ALTER TABLE ONLY public.comments
    ADD CONSTRAINT comments_workspace_id_author_id_fkey FOREIGN KEY (workspace_id, author_id) REFERENCES public.workspace_members(workspace_id, user_id);


--
-- Name: comments comments_workspace_id_project_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: taskpro_owner
--

ALTER TABLE ONLY public.comments
    ADD CONSTRAINT comments_workspace_id_project_id_fkey FOREIGN KEY (workspace_id, project_id) REFERENCES public.projects(workspace_id, id) ON DELETE CASCADE;


--
-- Name: custom_fields custom_fields_workspace_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: taskpro_owner
--

ALTER TABLE ONLY public.custom_fields
    ADD CONSTRAINT custom_fields_workspace_id_fkey FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: events events_workspace_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: taskpro_owner
--

ALTER TABLE ONLY public.events
    ADD CONSTRAINT events_workspace_id_fkey FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: exports exports_user_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: taskpro_owner
--

ALTER TABLE ONLY public.exports
    ADD CONSTRAINT exports_user_id_fkey FOREIGN KEY (user_id) REFERENCES auth.users(id) ON DELETE CASCADE;


--
-- Name: exports exports_workspace_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: taskpro_owner
--

ALTER TABLE ONLY public.exports
    ADD CONSTRAINT exports_workspace_id_fkey FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: files files_project_id_task_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: taskpro_owner
--

ALTER TABLE ONLY public.files
    ADD CONSTRAINT files_project_id_task_id_fkey FOREIGN KEY (project_id, task_id) REFERENCES public.tasks(project_id, id) ON UPDATE CASCADE ON DELETE CASCADE;


--
-- Name: files files_task_id_comment_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: taskpro_owner
--

ALTER TABLE ONLY public.files
    ADD CONSTRAINT files_task_id_comment_id_fkey FOREIGN KEY (task_id, comment_id) REFERENCES public.comments(task_id, id) ON DELETE SET NULL (comment_id);


--
-- Name: files files_workspace_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: taskpro_owner
--

ALTER TABLE ONLY public.files
    ADD CONSTRAINT files_workspace_id_fkey FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: files files_workspace_id_project_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: taskpro_owner
--

ALTER TABLE ONLY public.files
    ADD CONSTRAINT files_workspace_id_project_id_fkey FOREIGN KEY (workspace_id, project_id) REFERENCES public.projects(workspace_id, id) ON DELETE CASCADE;


--
-- Name: files files_workspace_id_uploaded_by_fkey; Type: FK CONSTRAINT; Schema: public; Owner: taskpro_owner
--

ALTER TABLE ONLY public.files
    ADD CONSTRAINT files_workspace_id_uploaded_by_fkey FOREIGN KEY (workspace_id, uploaded_by) REFERENCES public.workspace_members(workspace_id, user_id);


--
-- Name: idempotency_keys idempotency_keys_user_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: taskpro_owner
--

ALTER TABLE ONLY public.idempotency_keys
    ADD CONSTRAINT idempotency_keys_user_id_fkey FOREIGN KEY (user_id) REFERENCES auth.users(id) ON DELETE CASCADE;


--
-- Name: import_items import_items_workspace_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: taskpro_owner
--

ALTER TABLE ONLY public.import_items
    ADD CONSTRAINT import_items_workspace_id_fkey FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: import_items import_items_workspace_id_import_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: taskpro_owner
--

ALTER TABLE ONLY public.import_items
    ADD CONSTRAINT import_items_workspace_id_import_id_fkey FOREIGN KEY (workspace_id, import_id) REFERENCES public.imports(workspace_id, id) ON DELETE CASCADE;


--
-- Name: imports imports_workspace_id_created_by_fkey; Type: FK CONSTRAINT; Schema: public; Owner: taskpro_owner
--

ALTER TABLE ONLY public.imports
    ADD CONSTRAINT imports_workspace_id_created_by_fkey FOREIGN KEY (workspace_id, created_by) REFERENCES public.workspace_members(workspace_id, user_id);


--
-- Name: imports imports_workspace_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: taskpro_owner
--

ALTER TABLE ONLY public.imports
    ADD CONSTRAINT imports_workspace_id_fkey FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: invitations invitations_accepted_by_fkey; Type: FK CONSTRAINT; Schema: public; Owner: taskpro_owner
--

ALTER TABLE ONLY public.invitations
    ADD CONSTRAINT invitations_accepted_by_fkey FOREIGN KEY (accepted_by) REFERENCES auth.users(id);


--
-- Name: invitations invitations_invited_by_fkey; Type: FK CONSTRAINT; Schema: public; Owner: taskpro_owner
--

ALTER TABLE ONLY public.invitations
    ADD CONSTRAINT invitations_invited_by_fkey FOREIGN KEY (invited_by) REFERENCES auth.users(id);


--
-- Name: invitations invitations_workspace_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: taskpro_owner
--

ALTER TABLE ONLY public.invitations
    ADD CONSTRAINT invitations_workspace_id_fkey FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: invitations invitations_workspace_id_project_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: taskpro_owner
--

ALTER TABLE ONLY public.invitations
    ADD CONSTRAINT invitations_workspace_id_project_id_fkey FOREIGN KEY (workspace_id, project_id) REFERENCES public.projects(workspace_id, id) ON DELETE CASCADE;


--
-- Name: labels labels_workspace_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: taskpro_owner
--

ALTER TABLE ONLY public.labels
    ADD CONSTRAINT labels_workspace_id_fkey FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: notification_settings notification_settings_workspace_id_user_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: taskpro_owner
--

ALTER TABLE ONLY public.notification_settings
    ADD CONSTRAINT notification_settings_workspace_id_user_id_fkey FOREIGN KEY (workspace_id, user_id) REFERENCES public.workspace_members(workspace_id, user_id);


--
-- Name: notifications notifications_project_id_task_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: taskpro_owner
--

ALTER TABLE ONLY public.notifications
    ADD CONSTRAINT notifications_project_id_task_id_fkey FOREIGN KEY (project_id, task_id) REFERENCES public.tasks(project_id, id) ON UPDATE CASCADE ON DELETE CASCADE;


--
-- Name: notifications notifications_workspace_id_project_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: taskpro_owner
--

ALTER TABLE ONLY public.notifications
    ADD CONSTRAINT notifications_workspace_id_project_id_fkey FOREIGN KEY (workspace_id, project_id) REFERENCES public.projects(workspace_id, id) ON DELETE CASCADE;


--
-- Name: notifications notifications_workspace_id_user_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: taskpro_owner
--

ALTER TABLE ONLY public.notifications
    ADD CONSTRAINT notifications_workspace_id_user_id_fkey FOREIGN KEY (workspace_id, user_id) REFERENCES public.workspace_members(workspace_id, user_id);


--
-- Name: project_fields project_fields_workspace_id_field_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: taskpro_owner
--

ALTER TABLE ONLY public.project_fields
    ADD CONSTRAINT project_fields_workspace_id_field_id_fkey FOREIGN KEY (workspace_id, field_id) REFERENCES public.custom_fields(workspace_id, id) ON DELETE CASCADE;


--
-- Name: project_fields project_fields_workspace_id_project_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: taskpro_owner
--

ALTER TABLE ONLY public.project_fields
    ADD CONSTRAINT project_fields_workspace_id_project_id_fkey FOREIGN KEY (workspace_id, project_id) REFERENCES public.projects(workspace_id, id) ON DELETE CASCADE;


--
-- Name: project_members project_members_workspace_id_project_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: taskpro_owner
--

ALTER TABLE ONLY public.project_members
    ADD CONSTRAINT project_members_workspace_id_project_id_fkey FOREIGN KEY (workspace_id, project_id) REFERENCES public.projects(workspace_id, id) ON DELETE CASCADE;


--
-- Name: project_members project_members_workspace_id_role_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: taskpro_owner
--

ALTER TABLE ONLY public.project_members
    ADD CONSTRAINT project_members_workspace_id_role_id_fkey FOREIGN KEY (workspace_id, role_id) REFERENCES public.roles(workspace_id, id);


--
-- Name: project_members project_members_workspace_id_user_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: taskpro_owner
--

ALTER TABLE ONLY public.project_members
    ADD CONSTRAINT project_members_workspace_id_user_id_fkey FOREIGN KEY (workspace_id, user_id) REFERENCES public.workspace_members(workspace_id, user_id);


--
-- Name: projects projects_workspace_id_created_by_fkey; Type: FK CONSTRAINT; Schema: public; Owner: taskpro_owner
--

ALTER TABLE ONLY public.projects
    ADD CONSTRAINT projects_workspace_id_created_by_fkey FOREIGN KEY (workspace_id, created_by) REFERENCES public.workspace_members(workspace_id, user_id);


--
-- Name: projects projects_workspace_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: taskpro_owner
--

ALTER TABLE ONLY public.projects
    ADD CONSTRAINT projects_workspace_id_fkey FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: roles roles_workspace_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: taskpro_owner
--

ALTER TABLE ONLY public.roles
    ADD CONSTRAINT roles_workspace_id_fkey FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: statuses statuses_workspace_id_project_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: taskpro_owner
--

ALTER TABLE ONLY public.statuses
    ADD CONSTRAINT statuses_workspace_id_project_id_fkey FOREIGN KEY (workspace_id, project_id) REFERENCES public.projects(workspace_id, id) ON DELETE CASCADE;


--
-- Name: task_aliases task_aliases_project_id_task_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: taskpro_owner
--

ALTER TABLE ONLY public.task_aliases
    ADD CONSTRAINT task_aliases_project_id_task_id_fkey FOREIGN KEY (project_id, task_id) REFERENCES public.tasks(project_id, id) ON UPDATE CASCADE ON DELETE CASCADE;


--
-- Name: task_aliases task_aliases_workspace_id_project_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: taskpro_owner
--

ALTER TABLE ONLY public.task_aliases
    ADD CONSTRAINT task_aliases_workspace_id_project_id_fkey FOREIGN KEY (workspace_id, project_id) REFERENCES public.projects(workspace_id, id) ON DELETE CASCADE;


--
-- Name: task_labels task_labels_project_id_task_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: taskpro_owner
--

ALTER TABLE ONLY public.task_labels
    ADD CONSTRAINT task_labels_project_id_task_id_fkey FOREIGN KEY (project_id, task_id) REFERENCES public.tasks(project_id, id) ON UPDATE CASCADE ON DELETE CASCADE;


--
-- Name: task_labels task_labels_workspace_id_label_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: taskpro_owner
--

ALTER TABLE ONLY public.task_labels
    ADD CONSTRAINT task_labels_workspace_id_label_id_fkey FOREIGN KEY (workspace_id, label_id) REFERENCES public.labels(workspace_id, id) ON DELETE CASCADE;


--
-- Name: task_labels task_labels_workspace_id_project_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: taskpro_owner
--

ALTER TABLE ONLY public.task_labels
    ADD CONSTRAINT task_labels_workspace_id_project_id_fkey FOREIGN KEY (workspace_id, project_id) REFERENCES public.projects(workspace_id, id) ON DELETE CASCADE;


--
-- Name: task_links task_links_from_project_id_from_task_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: taskpro_owner
--

ALTER TABLE ONLY public.task_links
    ADD CONSTRAINT task_links_from_project_id_from_task_id_fkey FOREIGN KEY (from_project_id, from_task_id) REFERENCES public.tasks(project_id, id) ON UPDATE CASCADE ON DELETE CASCADE;


--
-- Name: task_links task_links_to_project_id_to_task_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: taskpro_owner
--

ALTER TABLE ONLY public.task_links
    ADD CONSTRAINT task_links_to_project_id_to_task_id_fkey FOREIGN KEY (to_project_id, to_task_id) REFERENCES public.tasks(project_id, id) ON UPDATE CASCADE ON DELETE CASCADE;


--
-- Name: task_links task_links_workspace_id_created_by_fkey; Type: FK CONSTRAINT; Schema: public; Owner: taskpro_owner
--

ALTER TABLE ONLY public.task_links
    ADD CONSTRAINT task_links_workspace_id_created_by_fkey FOREIGN KEY (workspace_id, created_by) REFERENCES public.workspace_members(workspace_id, user_id);


--
-- Name: task_links task_links_workspace_id_from_project_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: taskpro_owner
--

ALTER TABLE ONLY public.task_links
    ADD CONSTRAINT task_links_workspace_id_from_project_id_fkey FOREIGN KEY (workspace_id, from_project_id) REFERENCES public.projects(workspace_id, id) ON DELETE CASCADE;


--
-- Name: task_links task_links_workspace_id_to_project_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: taskpro_owner
--

ALTER TABLE ONLY public.task_links
    ADD CONSTRAINT task_links_workspace_id_to_project_id_fkey FOREIGN KEY (workspace_id, to_project_id) REFERENCES public.projects(workspace_id, id) ON DELETE CASCADE;


--
-- Name: task_types task_types_workspace_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: taskpro_owner
--

ALTER TABLE ONLY public.task_types
    ADD CONSTRAINT task_types_workspace_id_fkey FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: task_watchers task_watchers_project_id_task_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: taskpro_owner
--

ALTER TABLE ONLY public.task_watchers
    ADD CONSTRAINT task_watchers_project_id_task_id_fkey FOREIGN KEY (project_id, task_id) REFERENCES public.tasks(project_id, id) ON UPDATE CASCADE ON DELETE CASCADE;


--
-- Name: task_watchers task_watchers_workspace_id_project_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: taskpro_owner
--

ALTER TABLE ONLY public.task_watchers
    ADD CONSTRAINT task_watchers_workspace_id_project_id_fkey FOREIGN KEY (workspace_id, project_id) REFERENCES public.projects(workspace_id, id) ON DELETE CASCADE;


--
-- Name: task_watchers task_watchers_workspace_id_user_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: taskpro_owner
--

ALTER TABLE ONLY public.task_watchers
    ADD CONSTRAINT task_watchers_workspace_id_user_id_fkey FOREIGN KEY (workspace_id, user_id) REFERENCES public.workspace_members(workspace_id, user_id);


--
-- Name: tasks tasks_project_id_parent_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: taskpro_owner
--

ALTER TABLE ONLY public.tasks
    ADD CONSTRAINT tasks_project_id_parent_id_fkey FOREIGN KEY (project_id, parent_id) REFERENCES public.tasks(project_id, id) DEFERRABLE INITIALLY DEFERRED;


--
-- Name: tasks tasks_project_id_status_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: taskpro_owner
--

ALTER TABLE ONLY public.tasks
    ADD CONSTRAINT tasks_project_id_status_id_fkey FOREIGN KEY (project_id, status_id) REFERENCES public.statuses(project_id, id);


--
-- Name: tasks tasks_workspace_id_assignee_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: taskpro_owner
--

ALTER TABLE ONLY public.tasks
    ADD CONSTRAINT tasks_workspace_id_assignee_id_fkey FOREIGN KEY (workspace_id, assignee_id) REFERENCES public.workspace_members(workspace_id, user_id);


--
-- Name: tasks tasks_workspace_id_created_by_fkey; Type: FK CONSTRAINT; Schema: public; Owner: taskpro_owner
--

ALTER TABLE ONLY public.tasks
    ADD CONSTRAINT tasks_workspace_id_created_by_fkey FOREIGN KEY (workspace_id, created_by) REFERENCES public.workspace_members(workspace_id, user_id);


--
-- Name: tasks tasks_workspace_id_project_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: taskpro_owner
--

ALTER TABLE ONLY public.tasks
    ADD CONSTRAINT tasks_workspace_id_project_id_fkey FOREIGN KEY (workspace_id, project_id) REFERENCES public.projects(workspace_id, id) ON DELETE CASCADE;


--
-- Name: tasks tasks_workspace_id_type_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: taskpro_owner
--

ALTER TABLE ONLY public.tasks
    ADD CONSTRAINT tasks_workspace_id_type_id_fkey FOREIGN KEY (workspace_id, type_id) REFERENCES public.task_types(workspace_id, id);


--
-- Name: views views_workspace_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: taskpro_owner
--

ALTER TABLE ONLY public.views
    ADD CONSTRAINT views_workspace_id_fkey FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: views views_workspace_id_owner_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: taskpro_owner
--

ALTER TABLE ONLY public.views
    ADD CONSTRAINT views_workspace_id_owner_id_fkey FOREIGN KEY (workspace_id, owner_id) REFERENCES public.workspace_members(workspace_id, user_id);


--
-- Name: views views_workspace_id_project_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: taskpro_owner
--

ALTER TABLE ONLY public.views
    ADD CONSTRAINT views_workspace_id_project_id_fkey FOREIGN KEY (workspace_id, project_id) REFERENCES public.projects(workspace_id, id) ON DELETE CASCADE;


--
-- Name: webhook_deliveries webhook_deliveries_workspace_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: taskpro_owner
--

ALTER TABLE ONLY public.webhook_deliveries
    ADD CONSTRAINT webhook_deliveries_workspace_id_fkey FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: webhook_deliveries webhook_deliveries_workspace_id_webhook_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: taskpro_owner
--

ALTER TABLE ONLY public.webhook_deliveries
    ADD CONSTRAINT webhook_deliveries_workspace_id_webhook_id_fkey FOREIGN KEY (workspace_id, webhook_id) REFERENCES public.webhooks(workspace_id, id) ON DELETE CASCADE;


--
-- Name: webhooks webhooks_workspace_id_created_by_fkey; Type: FK CONSTRAINT; Schema: public; Owner: taskpro_owner
--

ALTER TABLE ONLY public.webhooks
    ADD CONSTRAINT webhooks_workspace_id_created_by_fkey FOREIGN KEY (workspace_id, created_by) REFERENCES public.workspace_members(workspace_id, user_id);


--
-- Name: webhooks webhooks_workspace_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: taskpro_owner
--

ALTER TABLE ONLY public.webhooks
    ADD CONSTRAINT webhooks_workspace_id_fkey FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: webhooks webhooks_workspace_id_project_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: taskpro_owner
--

ALTER TABLE ONLY public.webhooks
    ADD CONSTRAINT webhooks_workspace_id_project_id_fkey FOREIGN KEY (workspace_id, project_id) REFERENCES public.projects(workspace_id, id) ON DELETE CASCADE;


--
-- Name: workspace_counters workspace_counters_workspace_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: taskpro_owner
--

ALTER TABLE ONLY public.workspace_counters
    ADD CONSTRAINT workspace_counters_workspace_id_fkey FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: workspace_members workspace_members_user_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: taskpro_owner
--

ALTER TABLE ONLY public.workspace_members
    ADD CONSTRAINT workspace_members_user_id_fkey FOREIGN KEY (user_id) REFERENCES auth.users(id);


--
-- Name: workspace_members workspace_members_workspace_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: taskpro_owner
--

ALTER TABLE ONLY public.workspace_members
    ADD CONSTRAINT workspace_members_workspace_id_fkey FOREIGN KEY (workspace_id) REFERENCES public.workspaces(id) ON DELETE CASCADE;


--
-- Name: workspace_members workspace_members_workspace_id_role_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: taskpro_owner
--

ALTER TABLE ONLY public.workspace_members
    ADD CONSTRAINT workspace_members_workspace_id_role_id_fkey FOREIGN KEY (workspace_id, role_id) REFERENCES public.roles(workspace_id, id);


--
-- Name: comments app_add; Type: POLICY; Schema: public; Owner: taskpro_owner
--

CREATE POLICY app_add ON public.comments FOR INSERT TO taskpro_app WITH CHECK (((author_id = ( SELECT app.user_id() AS user_id)) AND (project_id = ANY (( SELECT app.projects_with('comments.write'::text) AS projects_with)::uuid[]))));


--
-- Name: custom_fields app_add; Type: POLICY; Schema: public; Owner: taskpro_owner
--

CREATE POLICY app_add ON public.custom_fields FOR INSERT TO taskpro_app WITH CHECK (((workspace_id = ( SELECT app.workspace_id() AS workspace_id)) AND ( SELECT app.can('fields.manage'::text) AS can)));


--
-- Name: events app_add; Type: POLICY; Schema: public; Owner: taskpro_owner
--

CREATE POLICY app_add ON public.events FOR INSERT TO taskpro_app WITH CHECK (((workspace_id = ( SELECT app.workspace_id() AS workspace_id)) AND (actor_id = ( SELECT app.user_id() AS user_id)) AND ((project_id IS NULL) OR (project_id = ANY (( SELECT app.projects_with('project.read'::text, true) AS projects_with)::uuid[])) OR (project_id = ANY (( SELECT app.deleted_projects() AS deleted_projects)::uuid[])))));


--
-- Name: files app_add; Type: POLICY; Schema: public; Owner: taskpro_owner
--

CREATE POLICY app_add ON public.files FOR INSERT TO taskpro_app WITH CHECK (((workspace_id = ( SELECT app.workspace_id() AS workspace_id)) AND (uploaded_by = ( SELECT app.user_id() AS user_id)) AND ((project_id IS NULL) OR (project_id = ANY (( SELECT app.projects_with('files.write'::text) AS projects_with)::uuid[])))));


--
-- Name: invitations app_add; Type: POLICY; Schema: public; Owner: taskpro_owner
--

CREATE POLICY app_add ON public.invitations FOR INSERT TO taskpro_app WITH CHECK (((workspace_id = ( SELECT app.workspace_id() AS workspace_id)) AND ( SELECT app.can('invitations.manage'::text) AS can) AND (invited_by = ( SELECT app.user_id() AS user_id)) AND app.may_give(role, NULL::uuid) AND ((project_id IS NULL) OR app.may_give_in(project_id, project_role, NULL::uuid))));


--
-- Name: labels app_add; Type: POLICY; Schema: public; Owner: taskpro_owner
--

CREATE POLICY app_add ON public.labels FOR INSERT TO taskpro_app WITH CHECK (((workspace_id = ( SELECT app.workspace_id() AS workspace_id)) AND ( SELECT app.can('labels.create'::text) AS can)));


--
-- Name: project_fields app_add; Type: POLICY; Schema: public; Owner: taskpro_owner
--

CREATE POLICY app_add ON public.project_fields FOR INSERT TO taskpro_app WITH CHECK ((project_id = ANY (( SELECT app.projects_with('project.manage'::text) AS projects_with)::uuid[])));


--
-- Name: project_members app_add; Type: POLICY; Schema: public; Owner: taskpro_owner
--

CREATE POLICY app_add ON public.project_members FOR INSERT TO taskpro_app WITH CHECK ((app.may_give_in(project_id, role, role_id) AND app.is_member(user_id)));


--
-- Name: statuses app_add; Type: POLICY; Schema: public; Owner: taskpro_owner
--

CREATE POLICY app_add ON public.statuses FOR INSERT TO taskpro_app WITH CHECK ((project_id = ANY (( SELECT app.projects_with('project.manage'::text) AS projects_with)::uuid[])));


--
-- Name: task_aliases app_add; Type: POLICY; Schema: public; Owner: taskpro_owner
--

CREATE POLICY app_add ON public.task_aliases FOR INSERT TO taskpro_app WITH CHECK (((project_id = ANY (( SELECT app.projects_with('tasks.create'::text) AS projects_with)::uuid[])) OR (project_id = ANY (( SELECT app.projects_with('tasks.edit'::text) AS projects_with)::uuid[]))));


--
-- Name: task_labels app_add; Type: POLICY; Schema: public; Owner: taskpro_owner
--

CREATE POLICY app_add ON public.task_labels FOR INSERT TO taskpro_app WITH CHECK (((project_id = ANY (( SELECT app.projects_with('tasks.create'::text) AS projects_with)::uuid[])) OR (project_id = ANY (( SELECT app.projects_with('tasks.edit'::text) AS projects_with)::uuid[]))));


--
-- Name: task_links app_add; Type: POLICY; Schema: public; Owner: taskpro_owner
--

CREATE POLICY app_add ON public.task_links FOR INSERT TO taskpro_app WITH CHECK (((created_by = ( SELECT app.user_id() AS user_id)) AND (from_project_id = ANY (( SELECT app.projects_with('project.read'::text) AS projects_with)::uuid[])) AND (to_project_id = ANY (( SELECT app.projects_with('project.read'::text) AS projects_with)::uuid[])) AND ((from_project_id = ANY (( SELECT app.projects_with('tasks.edit'::text) AS projects_with)::uuid[])) OR (to_project_id = ANY (( SELECT app.projects_with('tasks.edit'::text) AS projects_with)::uuid[])))));


--
-- Name: task_types app_add; Type: POLICY; Schema: public; Owner: taskpro_owner
--

CREATE POLICY app_add ON public.task_types FOR INSERT TO taskpro_app WITH CHECK (((workspace_id = ( SELECT app.workspace_id() AS workspace_id)) AND ( SELECT app.can('types.manage'::text) AS can)));


--
-- Name: task_watchers app_add; Type: POLICY; Schema: public; Owner: taskpro_owner
--

CREATE POLICY app_add ON public.task_watchers FOR INSERT TO taskpro_app WITH CHECK (((project_id = ANY (( SELECT app.projects_with('tasks.create'::text) AS projects_with)::uuid[])) OR (project_id = ANY (( SELECT app.projects_with('tasks.edit'::text) AS projects_with)::uuid[])) OR ((user_id = ( SELECT app.user_id() AS user_id)) AND (project_id = ANY (( SELECT app.projects_with('project.read'::text) AS projects_with)::uuid[])))));


--
-- Name: tasks app_add; Type: POLICY; Schema: public; Owner: taskpro_owner
--

CREATE POLICY app_add ON public.tasks FOR INSERT TO taskpro_app WITH CHECK (((created_by = ( SELECT app.user_id() AS user_id)) AND (project_id = ANY (( SELECT app.projects_with('tasks.create'::text) AS projects_with)::uuid[]))));


--
-- Name: imports app_author; Type: POLICY; Schema: public; Owner: taskpro_owner
--

CREATE POLICY app_author ON public.imports AS RESTRICTIVE FOR INSERT TO taskpro_app WITH CHECK ((created_by = ( SELECT app.user_id() AS user_id)));


--
-- Name: webhooks app_author; Type: POLICY; Schema: public; Owner: taskpro_owner
--

CREATE POLICY app_author ON public.webhooks AS RESTRICTIVE FOR INSERT TO taskpro_app WITH CHECK ((created_by = ( SELECT app.user_id() AS user_id)));


--
-- Name: comments app_change; Type: POLICY; Schema: public; Owner: taskpro_owner
--

CREATE POLICY app_change ON public.comments FOR UPDATE TO taskpro_app USING (((author_id = ( SELECT app.user_id() AS user_id)) AND (project_id = ANY (( SELECT app.projects_with('comments.write'::text) AS projects_with)::uuid[]))));


--
-- Name: custom_fields app_change; Type: POLICY; Schema: public; Owner: taskpro_owner
--

CREATE POLICY app_change ON public.custom_fields FOR UPDATE TO taskpro_app USING (((workspace_id = ( SELECT app.workspace_id() AS workspace_id)) AND ( SELECT app.can('fields.manage'::text) AS can)));


--
-- Name: files app_change; Type: POLICY; Schema: public; Owner: taskpro_owner
--

CREATE POLICY app_change ON public.files FOR UPDATE TO taskpro_app USING (((workspace_id = ( SELECT app.workspace_id() AS workspace_id)) AND (((uploaded_by = ( SELECT app.user_id() AS user_id)) AND ((project_id IS NULL) OR (project_id = ANY (( SELECT app.projects_with('files.write'::text) AS projects_with)::uuid[])))) OR (project_id = ANY (( SELECT app.projects_with('comments.moderate'::text) AS projects_with)::uuid[])))));


--
-- Name: invitations app_change; Type: POLICY; Schema: public; Owner: taskpro_owner
--

CREATE POLICY app_change ON public.invitations FOR UPDATE TO taskpro_app USING (((workspace_id = ( SELECT app.workspace_id() AS workspace_id)) AND ( SELECT app.can('invitations.manage'::text) AS can))) WITH CHECK (((workspace_id = ( SELECT app.workspace_id() AS workspace_id)) AND ( SELECT app.can('invitations.manage'::text) AS can) AND ((cancelled_at IS NOT NULL) OR (app.may_give(role, NULL::uuid) AND ((project_id IS NULL) OR app.may_give_in(project_id, project_role, NULL::uuid))))));


--
-- Name: labels app_change; Type: POLICY; Schema: public; Owner: taskpro_owner
--

CREATE POLICY app_change ON public.labels FOR UPDATE TO taskpro_app USING (((workspace_id = ( SELECT app.workspace_id() AS workspace_id)) AND ( SELECT app.can('labels.manage'::text) AS can)));


--
-- Name: notifications app_change; Type: POLICY; Schema: public; Owner: taskpro_owner
--

CREATE POLICY app_change ON public.notifications FOR UPDATE TO taskpro_app USING (((workspace_id = ( SELECT app.workspace_id() AS workspace_id)) AND (user_id = ( SELECT app.user_id() AS user_id))));


--
-- Name: project_fields app_change; Type: POLICY; Schema: public; Owner: taskpro_owner
--

CREATE POLICY app_change ON public.project_fields FOR UPDATE TO taskpro_app USING ((project_id = ANY (( SELECT app.projects_with('project.manage'::text) AS projects_with)::uuid[])));


--
-- Name: project_members app_change; Type: POLICY; Schema: public; Owner: taskpro_owner
--

CREATE POLICY app_change ON public.project_members FOR UPDATE TO taskpro_app USING (app.may_give_in(project_id, role, role_id));


--
-- Name: projects app_change; Type: POLICY; Schema: public; Owner: taskpro_owner
--

CREATE POLICY app_change ON public.projects FOR UPDATE TO taskpro_app USING (((id = ANY (( SELECT app.projects_with('project.members'::text, true) AS projects_with)::uuid[])) OR (id = ANY (( SELECT app.projects_with('project.delete'::text, true) AS projects_with)::uuid[])) OR (id = ANY (( SELECT app.projects_with('project.manage'::text, true) AS projects_with)::uuid[])) OR (id = ANY (( SELECT app.deleted_projects() AS deleted_projects)::uuid[]))));


--
-- Name: statuses app_change; Type: POLICY; Schema: public; Owner: taskpro_owner
--

CREATE POLICY app_change ON public.statuses FOR UPDATE TO taskpro_app USING ((project_id = ANY (( SELECT app.projects_with('project.manage'::text) AS projects_with)::uuid[])));


--
-- Name: task_types app_change; Type: POLICY; Schema: public; Owner: taskpro_owner
--

CREATE POLICY app_change ON public.task_types FOR UPDATE TO taskpro_app USING (((workspace_id = ( SELECT app.workspace_id() AS workspace_id)) AND ( SELECT app.can('types.manage'::text) AS can)));


--
-- Name: task_watchers app_change; Type: POLICY; Schema: public; Owner: taskpro_owner
--

CREATE POLICY app_change ON public.task_watchers FOR UPDATE TO taskpro_app USING (((user_id = ( SELECT app.user_id() AS user_id)) AND (project_id = ANY (( SELECT app.projects_with('project.read'::text) AS projects_with)::uuid[]))));


--
-- Name: tasks app_change; Type: POLICY; Schema: public; Owner: taskpro_owner
--

CREATE POLICY app_change ON public.tasks FOR UPDATE TO taskpro_app USING ((project_id = ANY (( SELECT app.projects_with('tasks.edit'::text) AS projects_with)::uuid[]))) WITH CHECK (((project_id = ANY (( SELECT app.projects_with('tasks.edit'::text) AS projects_with)::uuid[])) OR (project_id = ANY (( SELECT app.projects_with('tasks.create'::text) AS projects_with)::uuid[]))));


--
-- Name: workspace_members app_change; Type: POLICY; Schema: public; Owner: taskpro_owner
--

CREATE POLICY app_change ON public.workspace_members FOR UPDATE TO taskpro_app USING (((removed_at IS NULL) AND (workspace_id = ( SELECT app.workspace_id() AS workspace_id)) AND ( SELECT app.can('members.manage'::text) AS can) AND app.may_give(role, role_id))) WITH CHECK (((workspace_id = ( SELECT app.workspace_id() AS workspace_id)) AND ( SELECT app.can('members.manage'::text) AS can) AND app.may_give(role, role_id)));


--
-- Name: workspaces app_change; Type: POLICY; Schema: public; Owner: taskpro_owner
--

CREATE POLICY app_change ON public.workspaces FOR UPDATE TO taskpro_app USING (((id = ( SELECT app.workspace_id() AS workspace_id)) AND ( SELECT app.can('workspace.manage'::text) AS can)));


--
-- Name: events app_links; Type: POLICY; Schema: public; Owner: taskpro_owner
--

CREATE POLICY app_links ON public.events AS RESTRICTIVE FOR SELECT TO taskpro_app USING (((kind <> ALL (ARRAY['task.linked'::text, 'task.unlinked'::text])) OR (EXISTS ( SELECT
   FROM public.tasks t
  WHERE (t.id = ((events.data ->> 'other_task_id'::text))::uuid)))));


--
-- Name: exports app_own; Type: POLICY; Schema: public; Owner: taskpro_owner
--

CREATE POLICY app_own ON public.exports TO taskpro_app USING (((user_id = ( SELECT app.user_id() AS user_id)) AND
CASE kind
    WHEN 'personal'::text THEN (workspace_id IS NULL)
    WHEN 'project'::text THEN ((workspace_id = ( SELECT app.workspace_id() AS workspace_id)) AND (project_id = ANY (( SELECT app.projects_with('project.export'::text, true) AS projects_with)::uuid[])))
    WHEN 'workspace'::text THEN ((workspace_id = ( SELECT app.workspace_id() AS workspace_id)) AND ( SELECT app.can('workspace.export'::text) AS can))
    ELSE ((workspace_id = ( SELECT app.workspace_id() AS workspace_id)) AND ( SELECT app.can('audit.read'::text) AS can))
END));


--
-- Name: idempotency_keys app_own; Type: POLICY; Schema: public; Owner: taskpro_owner
--

CREATE POLICY app_own ON public.idempotency_keys TO taskpro_app USING ((user_id = ( SELECT app.user_id() AS user_id)));


--
-- Name: notification_settings app_own; Type: POLICY; Schema: public; Owner: taskpro_owner
--

CREATE POLICY app_own ON public.notification_settings TO taskpro_app USING (((workspace_id = ( SELECT app.workspace_id() AS workspace_id)) AND (user_id = ( SELECT app.user_id() AS user_id))));


--
-- Name: views app_own; Type: POLICY; Schema: public; Owner: taskpro_owner
--

CREATE POLICY app_own ON public.views TO taskpro_app USING (((workspace_id = ( SELECT app.workspace_id() AS workspace_id)) AND (owner_id = ( SELECT app.user_id() AS user_id)) AND ( SELECT app.can('views.own'::text) AS can))) WITH CHECK (((workspace_id = ( SELECT app.workspace_id() AS workspace_id)) AND (owner_id = ( SELECT app.user_id() AS user_id)) AND ( SELECT app.can('views.own'::text) AS can) AND ((project_id IS NULL) OR (project_id = ANY (( SELECT app.projects_with('project.read'::text) AS projects_with)::uuid[])))));


--
-- Name: comments app_read; Type: POLICY; Schema: public; Owner: taskpro_owner
--

CREATE POLICY app_read ON public.comments FOR SELECT TO taskpro_app USING ((project_id = ANY (( SELECT app.projects_with('project.read'::text, true) AS projects_with)::uuid[])));


--
-- Name: custom_fields app_read; Type: POLICY; Schema: public; Owner: taskpro_owner
--

CREATE POLICY app_read ON public.custom_fields FOR SELECT TO taskpro_app USING (((workspace_id = ( SELECT app.workspace_id() AS workspace_id)) AND (( SELECT app.is_full_member() AS is_full_member) OR (id IN ( SELECT pf.field_id
   FROM public.project_fields pf)))));


--
-- Name: events app_read; Type: POLICY; Schema: public; Owner: taskpro_owner
--

CREATE POLICY app_read ON public.events FOR SELECT TO taskpro_app USING (((workspace_id = ( SELECT app.workspace_id() AS workspace_id)) AND (
CASE audience
    WHEN 'project'::text THEN (project_id = ANY (( SELECT app.projects_with('project.read'::text, true) AS projects_with)::uuid[]))
    WHEN 'workspace'::text THEN true
    WHEN 'members'::text THEN ( SELECT app.is_full_member() AS is_full_member)
    WHEN 'person'::text THEN (person_id = ( SELECT app.user_id() AS user_id))
    ELSE false
END OR (is_audit AND ( SELECT app.can('audit.read'::text) AS can)))));


--
-- Name: files app_read; Type: POLICY; Schema: public; Owner: taskpro_owner
--

CREATE POLICY app_read ON public.files FOR SELECT TO taskpro_app USING (((workspace_id = ( SELECT app.workspace_id() AS workspace_id)) AND ((project_id = ANY (( SELECT app.projects_with('project.read'::text, true) AS projects_with)::uuid[])) OR ((project_id IS NULL) AND (uploaded_by = ( SELECT app.user_id() AS user_id))))));


--
-- Name: import_items app_read; Type: POLICY; Schema: public; Owner: taskpro_owner
--

CREATE POLICY app_read ON public.import_items FOR SELECT TO taskpro_app USING ((EXISTS ( SELECT
   FROM public.imports i
  WHERE (i.id = import_items.import_id))));


--
-- Name: invitations app_read; Type: POLICY; Schema: public; Owner: taskpro_owner
--

CREATE POLICY app_read ON public.invitations FOR SELECT TO taskpro_app USING (((workspace_id = ( SELECT app.workspace_id() AS workspace_id)) AND ( SELECT app.can('invitations.manage'::text) AS can)));


--
-- Name: labels app_read; Type: POLICY; Schema: public; Owner: taskpro_owner
--

CREATE POLICY app_read ON public.labels FOR SELECT TO taskpro_app USING (((workspace_id = ( SELECT app.workspace_id() AS workspace_id)) AND (( SELECT app.is_full_member() AS is_full_member) OR (id IN ( SELECT tl.label_id
   FROM public.task_labels tl)))));


--
-- Name: notifications app_read; Type: POLICY; Schema: public; Owner: taskpro_owner
--

CREATE POLICY app_read ON public.notifications FOR SELECT TO taskpro_app USING (((workspace_id = ( SELECT app.workspace_id() AS workspace_id)) AND (user_id = ( SELECT app.user_id() AS user_id)) AND ((project_id IS NULL) OR (project_id = ANY (( SELECT app.projects_with('project.read'::text, true) AS projects_with)::uuid[])))));


--
-- Name: project_fields app_read; Type: POLICY; Schema: public; Owner: taskpro_owner
--

CREATE POLICY app_read ON public.project_fields FOR SELECT TO taskpro_app USING ((project_id = ANY (( SELECT app.projects_with('project.read'::text, true) AS projects_with)::uuid[])));


--
-- Name: project_members app_read; Type: POLICY; Schema: public; Owner: taskpro_owner
--

CREATE POLICY app_read ON public.project_members FOR SELECT TO taskpro_app USING ((project_id = ANY (( SELECT app.projects_with('project.read'::text, true) AS projects_with)::uuid[])));


--
-- Name: projects app_read; Type: POLICY; Schema: public; Owner: taskpro_owner
--

CREATE POLICY app_read ON public.projects FOR SELECT TO taskpro_app USING (((id = ANY (( SELECT app.projects_with('project.read'::text, true) AS projects_with)::uuid[])) OR (id = ANY (( SELECT app.deleted_projects() AS deleted_projects)::uuid[]))));


--
-- Name: roles app_read; Type: POLICY; Schema: public; Owner: taskpro_owner
--

CREATE POLICY app_read ON public.roles FOR SELECT TO taskpro_app USING ((workspace_id = ( SELECT app.workspace_id() AS workspace_id)));


--
-- Name: statuses app_read; Type: POLICY; Schema: public; Owner: taskpro_owner
--

CREATE POLICY app_read ON public.statuses FOR SELECT TO taskpro_app USING ((project_id = ANY (( SELECT app.projects_with('project.read'::text, true) AS projects_with)::uuid[])));


--
-- Name: task_aliases app_read; Type: POLICY; Schema: public; Owner: taskpro_owner
--

CREATE POLICY app_read ON public.task_aliases FOR SELECT TO taskpro_app USING ((project_id = ANY (( SELECT app.projects_with('project.read'::text, true) AS projects_with)::uuid[])));


--
-- Name: task_labels app_read; Type: POLICY; Schema: public; Owner: taskpro_owner
--

CREATE POLICY app_read ON public.task_labels FOR SELECT TO taskpro_app USING ((project_id = ANY (( SELECT app.projects_with('project.read'::text, true) AS projects_with)::uuid[])));


--
-- Name: task_links app_read; Type: POLICY; Schema: public; Owner: taskpro_owner
--

CREATE POLICY app_read ON public.task_links FOR SELECT TO taskpro_app USING (((from_project_id = ANY (( SELECT app.projects_with('project.read'::text, true) AS projects_with)::uuid[])) AND (to_project_id = ANY (( SELECT app.projects_with('project.read'::text, true) AS projects_with)::uuid[]))));


--
-- Name: task_types app_read; Type: POLICY; Schema: public; Owner: taskpro_owner
--

CREATE POLICY app_read ON public.task_types FOR SELECT TO taskpro_app USING ((workspace_id = ( SELECT app.workspace_id() AS workspace_id)));


--
-- Name: task_watchers app_read; Type: POLICY; Schema: public; Owner: taskpro_owner
--

CREATE POLICY app_read ON public.task_watchers FOR SELECT TO taskpro_app USING ((project_id = ANY (( SELECT app.projects_with('project.read'::text, true) AS projects_with)::uuid[])));


--
-- Name: tasks app_read; Type: POLICY; Schema: public; Owner: taskpro_owner
--

CREATE POLICY app_read ON public.tasks FOR SELECT TO taskpro_app USING ((project_id = ANY (( SELECT app.projects_with('project.read'::text, true) AS projects_with)::uuid[])));


--
-- Name: views app_read; Type: POLICY; Schema: public; Owner: taskpro_owner
--

CREATE POLICY app_read ON public.views FOR SELECT TO taskpro_app USING (((workspace_id = ( SELECT app.workspace_id() AS workspace_id)) AND ((owner_id = ( SELECT app.user_id() AS user_id)) OR (shared AND
CASE
    WHEN (project_id IS NULL) THEN ( SELECT app.is_full_member() AS is_full_member)
    ELSE (project_id = ANY (( SELECT app.projects_with('project.read'::text, true) AS projects_with)::uuid[]))
END))));


--
-- Name: webhook_deliveries app_read; Type: POLICY; Schema: public; Owner: taskpro_owner
--

CREATE POLICY app_read ON public.webhook_deliveries FOR SELECT TO taskpro_app USING ((webhook_id IN ( SELECT w.id
   FROM public.webhooks w)));


--
-- Name: workspace_counters app_read; Type: POLICY; Schema: public; Owner: taskpro_owner
--

CREATE POLICY app_read ON public.workspace_counters FOR SELECT TO taskpro_app USING ((workspace_id = ( SELECT app.workspace_id() AS workspace_id)));


--
-- Name: workspace_members app_read; Type: POLICY; Schema: public; Owner: taskpro_owner
--

CREATE POLICY app_read ON public.workspace_members FOR SELECT TO taskpro_app USING (((workspace_id = ( SELECT app.workspace_id() AS workspace_id)) AND (( SELECT app.can('members.read'::text) AS can) OR (user_id = ( SELECT app.user_id() AS user_id)))));


--
-- Name: workspaces app_read; Type: POLICY; Schema: public; Owner: taskpro_owner
--

CREATE POLICY app_read ON public.workspaces FOR SELECT TO taskpro_app USING ((id = ANY (( SELECT app.my_workspaces() AS my_workspaces)::uuid[])));


--
-- Name: comments app_remove; Type: POLICY; Schema: public; Owner: taskpro_owner
--

CREATE POLICY app_remove ON public.comments FOR DELETE TO taskpro_app USING ((((author_id = ( SELECT app.user_id() AS user_id)) AND (project_id = ANY (( SELECT app.projects_with('comments.write'::text) AS projects_with)::uuid[]))) OR (project_id = ANY (( SELECT app.projects_with('comments.moderate'::text) AS projects_with)::uuid[]))));


--
-- Name: labels app_remove; Type: POLICY; Schema: public; Owner: taskpro_owner
--

CREATE POLICY app_remove ON public.labels FOR DELETE TO taskpro_app USING (((workspace_id = ( SELECT app.workspace_id() AS workspace_id)) AND ( SELECT app.can('labels.manage'::text) AS can)));


--
-- Name: project_fields app_remove; Type: POLICY; Schema: public; Owner: taskpro_owner
--

CREATE POLICY app_remove ON public.project_fields FOR DELETE TO taskpro_app USING ((project_id = ANY (( SELECT app.projects_with('project.manage'::text) AS projects_with)::uuid[])));


--
-- Name: project_members app_remove; Type: POLICY; Schema: public; Owner: taskpro_owner
--

CREATE POLICY app_remove ON public.project_members FOR DELETE TO taskpro_app USING ((((user_id = ( SELECT app.user_id() AS user_id)) AND (project_id = ANY (( SELECT app.projects_with('project.read'::text, true) AS projects_with)::uuid[]))) OR app.may_give_in(project_id, role, role_id)));


--
-- Name: statuses app_remove; Type: POLICY; Schema: public; Owner: taskpro_owner
--

CREATE POLICY app_remove ON public.statuses FOR DELETE TO taskpro_app USING ((project_id = ANY (( SELECT app.projects_with('project.manage'::text) AS projects_with)::uuid[])));


--
-- Name: task_labels app_remove; Type: POLICY; Schema: public; Owner: taskpro_owner
--

CREATE POLICY app_remove ON public.task_labels FOR DELETE TO taskpro_app USING ((project_id = ANY (( SELECT app.projects_with('tasks.edit'::text) AS projects_with)::uuid[])));


--
-- Name: task_links app_remove; Type: POLICY; Schema: public; Owner: taskpro_owner
--

CREATE POLICY app_remove ON public.task_links FOR DELETE TO taskpro_app USING (((from_project_id = ANY (( SELECT app.projects_with('project.read'::text) AS projects_with)::uuid[])) AND (to_project_id = ANY (( SELECT app.projects_with('project.read'::text) AS projects_with)::uuid[])) AND ((from_project_id = ANY (( SELECT app.projects_with('tasks.edit'::text) AS projects_with)::uuid[])) OR (to_project_id = ANY (( SELECT app.projects_with('tasks.edit'::text) AS projects_with)::uuid[])))));


--
-- Name: webhook_deliveries app_retry; Type: POLICY; Schema: public; Owner: taskpro_owner
--

CREATE POLICY app_retry ON public.webhook_deliveries FOR UPDATE TO taskpro_app USING ((webhook_id IN ( SELECT w.id
   FROM public.webhooks w)));


--
-- Name: imports app_use; Type: POLICY; Schema: public; Owner: taskpro_owner
--

CREATE POLICY app_use ON public.imports TO taskpro_app USING (((workspace_id = ( SELECT app.workspace_id() AS workspace_id)) AND (created_by = ( SELECT app.user_id() AS user_id)) AND ( SELECT app.can('imports.run'::text) AS can)));


--
-- Name: roles app_use; Type: POLICY; Schema: public; Owner: taskpro_owner
--

CREATE POLICY app_use ON public.roles TO taskpro_app USING (((workspace_id = ( SELECT app.workspace_id() AS workspace_id)) AND ( SELECT app.can('roles.manage'::text) AS can) AND
CASE scope
    WHEN 'workspace'::text THEN (permissions <@ ( SELECT app.my_permissions() AS my_permissions))
    ELSE (( SELECT app.can('projects.manage_open'::text) AS can) AND ( SELECT app.can('projects.join'::text) AS can))
END));


--
-- Name: webhooks app_use; Type: POLICY; Schema: public; Owner: taskpro_owner
--

CREATE POLICY app_use ON public.webhooks TO taskpro_app USING (((workspace_id = ( SELECT app.workspace_id() AS workspace_id)) AND
CASE
    WHEN (project_id IS NULL) THEN ( SELECT app.can('webhooks.manage'::text) AS can)
    ELSE (project_id = ANY (( SELECT app.projects_with('project.manage'::text) AS projects_with)::uuid[]))
END));


--
-- Name: workspaces auth_restore; Type: POLICY; Schema: public; Owner: taskpro_owner
--

CREATE POLICY auth_restore ON public.workspaces FOR UPDATE TO taskpro_auth USING (true);


--
-- Name: events auth_use; Type: POLICY; Schema: public; Owner: taskpro_owner
--

CREATE POLICY auth_use ON public.events FOR INSERT TO taskpro_auth WITH CHECK (true);


--
-- Name: invitations auth_use; Type: POLICY; Schema: public; Owner: taskpro_owner
--

CREATE POLICY auth_use ON public.invitations TO taskpro_auth USING (true);


--
-- Name: project_members auth_use; Type: POLICY; Schema: public; Owner: taskpro_owner
--

CREATE POLICY auth_use ON public.project_members FOR INSERT TO taskpro_auth WITH CHECK (true);


--
-- Name: projects auth_use; Type: POLICY; Schema: public; Owner: taskpro_owner
--

CREATE POLICY auth_use ON public.projects FOR SELECT TO taskpro_auth USING (true);


--
-- Name: roles auth_use; Type: POLICY; Schema: public; Owner: taskpro_owner
--

CREATE POLICY auth_use ON public.roles FOR SELECT TO taskpro_auth USING (true);


--
-- Name: workspace_counters auth_use; Type: POLICY; Schema: public; Owner: taskpro_owner
--

CREATE POLICY auth_use ON public.workspace_counters TO taskpro_auth USING (true);


--
-- Name: workspace_members auth_use; Type: POLICY; Schema: public; Owner: taskpro_owner
--

CREATE POLICY auth_use ON public.workspace_members TO taskpro_auth USING (true);


--
-- Name: workspaces auth_use; Type: POLICY; Schema: public; Owner: taskpro_owner
--

CREATE POLICY auth_use ON public.workspaces FOR SELECT TO taskpro_auth USING (true);


--
-- Name: comments; Type: ROW SECURITY; Schema: public; Owner: taskpro_owner
--

ALTER TABLE public.comments ENABLE ROW LEVEL SECURITY;

--
-- Name: custom_fields; Type: ROW SECURITY; Schema: public; Owner: taskpro_owner
--

ALTER TABLE public.custom_fields ENABLE ROW LEVEL SECURITY;

--
-- Name: events; Type: ROW SECURITY; Schema: public; Owner: taskpro_owner
--

ALTER TABLE public.events ENABLE ROW LEVEL SECURITY;

--
-- Name: exports; Type: ROW SECURITY; Schema: public; Owner: taskpro_owner
--

ALTER TABLE public.exports ENABLE ROW LEVEL SECURITY;

--
-- Name: files; Type: ROW SECURITY; Schema: public; Owner: taskpro_owner
--

ALTER TABLE public.files ENABLE ROW LEVEL SECURITY;

--
-- Name: idempotency_keys; Type: ROW SECURITY; Schema: public; Owner: taskpro_owner
--

ALTER TABLE public.idempotency_keys ENABLE ROW LEVEL SECURITY;

--
-- Name: import_items; Type: ROW SECURITY; Schema: public; Owner: taskpro_owner
--

ALTER TABLE public.import_items ENABLE ROW LEVEL SECURITY;

--
-- Name: imports; Type: ROW SECURITY; Schema: public; Owner: taskpro_owner
--

ALTER TABLE public.imports ENABLE ROW LEVEL SECURITY;

--
-- Name: invitations; Type: ROW SECURITY; Schema: public; Owner: taskpro_owner
--

ALTER TABLE public.invitations ENABLE ROW LEVEL SECURITY;

--
-- Name: labels; Type: ROW SECURITY; Schema: public; Owner: taskpro_owner
--

ALTER TABLE public.labels ENABLE ROW LEVEL SECURITY;

--
-- Name: notification_settings; Type: ROW SECURITY; Schema: public; Owner: taskpro_owner
--

ALTER TABLE public.notification_settings ENABLE ROW LEVEL SECURITY;

--
-- Name: notifications; Type: ROW SECURITY; Schema: public; Owner: taskpro_owner
--

ALTER TABLE public.notifications ENABLE ROW LEVEL SECURITY;

--
-- Name: project_fields; Type: ROW SECURITY; Schema: public; Owner: taskpro_owner
--

ALTER TABLE public.project_fields ENABLE ROW LEVEL SECURITY;

--
-- Name: project_members; Type: ROW SECURITY; Schema: public; Owner: taskpro_owner
--

ALTER TABLE public.project_members ENABLE ROW LEVEL SECURITY;

--
-- Name: projects; Type: ROW SECURITY; Schema: public; Owner: taskpro_owner
--

ALTER TABLE public.projects ENABLE ROW LEVEL SECURITY;

--
-- Name: roles; Type: ROW SECURITY; Schema: public; Owner: taskpro_owner
--

ALTER TABLE public.roles ENABLE ROW LEVEL SECURITY;

--
-- Name: statuses; Type: ROW SECURITY; Schema: public; Owner: taskpro_owner
--

ALTER TABLE public.statuses ENABLE ROW LEVEL SECURITY;

--
-- Name: task_aliases; Type: ROW SECURITY; Schema: public; Owner: taskpro_owner
--

ALTER TABLE public.task_aliases ENABLE ROW LEVEL SECURITY;

--
-- Name: task_labels; Type: ROW SECURITY; Schema: public; Owner: taskpro_owner
--

ALTER TABLE public.task_labels ENABLE ROW LEVEL SECURITY;

--
-- Name: task_links; Type: ROW SECURITY; Schema: public; Owner: taskpro_owner
--

ALTER TABLE public.task_links ENABLE ROW LEVEL SECURITY;

--
-- Name: task_types; Type: ROW SECURITY; Schema: public; Owner: taskpro_owner
--

ALTER TABLE public.task_types ENABLE ROW LEVEL SECURITY;

--
-- Name: task_watchers; Type: ROW SECURITY; Schema: public; Owner: taskpro_owner
--

ALTER TABLE public.task_watchers ENABLE ROW LEVEL SECURITY;

--
-- Name: tasks; Type: ROW SECURITY; Schema: public; Owner: taskpro_owner
--

ALTER TABLE public.tasks ENABLE ROW LEVEL SECURITY;

--
-- Name: views; Type: ROW SECURITY; Schema: public; Owner: taskpro_owner
--

ALTER TABLE public.views ENABLE ROW LEVEL SECURITY;

--
-- Name: webhook_deliveries; Type: ROW SECURITY; Schema: public; Owner: taskpro_owner
--

ALTER TABLE public.webhook_deliveries ENABLE ROW LEVEL SECURITY;

--
-- Name: webhooks; Type: ROW SECURITY; Schema: public; Owner: taskpro_owner
--

ALTER TABLE public.webhooks ENABLE ROW LEVEL SECURITY;

--
-- Name: events worker_add; Type: POLICY; Schema: public; Owner: taskpro_owner
--

CREATE POLICY worker_add ON public.events FOR INSERT TO taskpro_worker WITH CHECK (true);


--
-- Name: events worker_blank; Type: POLICY; Schema: public; Owner: taskpro_owner
--

CREATE POLICY worker_blank ON public.events FOR UPDATE TO taskpro_worker USING (true);


--
-- Name: events worker_purge; Type: POLICY; Schema: public; Owner: taskpro_owner
--

CREATE POLICY worker_purge ON public.events FOR DELETE TO taskpro_worker USING ((NOT is_audit));


--
-- Name: events worker_read; Type: POLICY; Schema: public; Owner: taskpro_owner
--

CREATE POLICY worker_read ON public.events FOR SELECT TO taskpro_worker USING (true);


--
-- Name: comments worker_use; Type: POLICY; Schema: public; Owner: taskpro_owner
--

CREATE POLICY worker_use ON public.comments TO taskpro_worker USING (true);


--
-- Name: custom_fields worker_use; Type: POLICY; Schema: public; Owner: taskpro_owner
--

CREATE POLICY worker_use ON public.custom_fields TO taskpro_worker USING (true);


--
-- Name: exports worker_use; Type: POLICY; Schema: public; Owner: taskpro_owner
--

CREATE POLICY worker_use ON public.exports TO taskpro_worker USING (true);


--
-- Name: files worker_use; Type: POLICY; Schema: public; Owner: taskpro_owner
--

CREATE POLICY worker_use ON public.files TO taskpro_worker USING (true);


--
-- Name: idempotency_keys worker_use; Type: POLICY; Schema: public; Owner: taskpro_owner
--

CREATE POLICY worker_use ON public.idempotency_keys TO taskpro_worker USING (true);


--
-- Name: import_items worker_use; Type: POLICY; Schema: public; Owner: taskpro_owner
--

CREATE POLICY worker_use ON public.import_items TO taskpro_worker USING (true);


--
-- Name: imports worker_use; Type: POLICY; Schema: public; Owner: taskpro_owner
--

CREATE POLICY worker_use ON public.imports TO taskpro_worker USING (true);


--
-- Name: invitations worker_use; Type: POLICY; Schema: public; Owner: taskpro_owner
--

CREATE POLICY worker_use ON public.invitations TO taskpro_worker USING (true);


--
-- Name: labels worker_use; Type: POLICY; Schema: public; Owner: taskpro_owner
--

CREATE POLICY worker_use ON public.labels TO taskpro_worker USING (true);


--
-- Name: notification_settings worker_use; Type: POLICY; Schema: public; Owner: taskpro_owner
--

CREATE POLICY worker_use ON public.notification_settings TO taskpro_worker USING (true);


--
-- Name: notifications worker_use; Type: POLICY; Schema: public; Owner: taskpro_owner
--

CREATE POLICY worker_use ON public.notifications TO taskpro_worker USING (true);


--
-- Name: project_fields worker_use; Type: POLICY; Schema: public; Owner: taskpro_owner
--

CREATE POLICY worker_use ON public.project_fields TO taskpro_worker USING (true);


--
-- Name: project_members worker_use; Type: POLICY; Schema: public; Owner: taskpro_owner
--

CREATE POLICY worker_use ON public.project_members TO taskpro_worker USING (true);


--
-- Name: projects worker_use; Type: POLICY; Schema: public; Owner: taskpro_owner
--

CREATE POLICY worker_use ON public.projects TO taskpro_worker USING (true);


--
-- Name: roles worker_use; Type: POLICY; Schema: public; Owner: taskpro_owner
--

CREATE POLICY worker_use ON public.roles TO taskpro_worker USING (true);


--
-- Name: statuses worker_use; Type: POLICY; Schema: public; Owner: taskpro_owner
--

CREATE POLICY worker_use ON public.statuses TO taskpro_worker USING (true);


--
-- Name: task_aliases worker_use; Type: POLICY; Schema: public; Owner: taskpro_owner
--

CREATE POLICY worker_use ON public.task_aliases TO taskpro_worker USING (true);


--
-- Name: task_labels worker_use; Type: POLICY; Schema: public; Owner: taskpro_owner
--

CREATE POLICY worker_use ON public.task_labels TO taskpro_worker USING (true);


--
-- Name: task_links worker_use; Type: POLICY; Schema: public; Owner: taskpro_owner
--

CREATE POLICY worker_use ON public.task_links TO taskpro_worker USING (true);


--
-- Name: task_types worker_use; Type: POLICY; Schema: public; Owner: taskpro_owner
--

CREATE POLICY worker_use ON public.task_types TO taskpro_worker USING (true);


--
-- Name: task_watchers worker_use; Type: POLICY; Schema: public; Owner: taskpro_owner
--

CREATE POLICY worker_use ON public.task_watchers TO taskpro_worker USING (true);


--
-- Name: tasks worker_use; Type: POLICY; Schema: public; Owner: taskpro_owner
--

CREATE POLICY worker_use ON public.tasks TO taskpro_worker USING (true);


--
-- Name: views worker_use; Type: POLICY; Schema: public; Owner: taskpro_owner
--

CREATE POLICY worker_use ON public.views TO taskpro_worker USING (true);


--
-- Name: webhook_deliveries worker_use; Type: POLICY; Schema: public; Owner: taskpro_owner
--

CREATE POLICY worker_use ON public.webhook_deliveries TO taskpro_worker USING (true);


--
-- Name: webhooks worker_use; Type: POLICY; Schema: public; Owner: taskpro_owner
--

CREATE POLICY worker_use ON public.webhooks TO taskpro_worker USING (true);


--
-- Name: workspace_counters worker_use; Type: POLICY; Schema: public; Owner: taskpro_owner
--

CREATE POLICY worker_use ON public.workspace_counters TO taskpro_worker USING (true);


--
-- Name: workspace_members worker_use; Type: POLICY; Schema: public; Owner: taskpro_owner
--

CREATE POLICY worker_use ON public.workspace_members TO taskpro_worker USING (true);


--
-- Name: workspaces worker_use; Type: POLICY; Schema: public; Owner: taskpro_owner
--

CREATE POLICY worker_use ON public.workspaces TO taskpro_worker USING (true);


--
-- Name: workspace_counters; Type: ROW SECURITY; Schema: public; Owner: taskpro_owner
--

ALTER TABLE public.workspace_counters ENABLE ROW LEVEL SECURITY;

--
-- Name: workspace_members; Type: ROW SECURITY; Schema: public; Owner: taskpro_owner
--

ALTER TABLE public.workspace_members ENABLE ROW LEVEL SECURITY;

--
-- Name: workspaces; Type: ROW SECURITY; Schema: public; Owner: taskpro_owner
--

ALTER TABLE public.workspaces ENABLE ROW LEVEL SECURITY;

--
-- Name: SCHEMA app; Type: ACL; Schema: -; Owner: taskpro_owner
--

GRANT USAGE ON SCHEMA app TO taskpro_app;
GRANT USAGE ON SCHEMA app TO taskpro_auth;
GRANT USAGE ON SCHEMA app TO taskpro_worker;


--
-- Name: SCHEMA auth; Type: ACL; Schema: -; Owner: taskpro_owner
--

GRANT USAGE ON SCHEMA auth TO taskpro_auth;
GRANT USAGE ON SCHEMA auth TO taskpro_worker;


--
-- Name: SCHEMA public; Type: ACL; Schema: -; Owner: pg_database_owner
--

GRANT USAGE ON SCHEMA public TO taskpro_app;
GRANT USAGE ON SCHEMA public TO taskpro_auth;
GRANT USAGE ON SCHEMA public TO taskpro_worker;


--
-- Name: SCHEMA river; Type: ACL; Schema: -; Owner: taskpro_owner
--

GRANT USAGE ON SCHEMA river TO taskpro_app;
GRANT USAGE ON SCHEMA river TO taskpro_auth;
GRANT USAGE ON SCHEMA river TO taskpro_worker;


--
-- Name: FUNCTION audit_address(entry bigint); Type: ACL; Schema: app; Owner: taskpro_owner
--

REVOKE ALL ON FUNCTION app.audit_address(entry bigint) FROM PUBLIC;
GRANT ALL ON FUNCTION app.audit_address(entry bigint) TO taskpro_app;


--
-- Name: FUNCTION can(permission text); Type: ACL; Schema: app; Owner: taskpro_owner
--

REVOKE ALL ON FUNCTION app.can(permission text) FROM PUBLIC;
GRANT ALL ON FUNCTION app.can(permission text) TO taskpro_app;
GRANT ALL ON FUNCTION app.can(permission text) TO taskpro_worker;


--
-- Name: FUNCTION category_changed(); Type: ACL; Schema: app; Owner: taskpro_owner
--

REVOKE ALL ON FUNCTION app.category_changed() FROM PUBLIC;
GRANT ALL ON FUNCTION app.category_changed() TO taskpro_app;
GRANT ALL ON FUNCTION app.category_changed() TO taskpro_worker;


--
-- Name: FUNCTION comment_edited(); Type: ACL; Schema: app; Owner: taskpro_owner
--

REVOKE ALL ON FUNCTION app.comment_edited() FROM PUBLIC;
GRANT ALL ON FUNCTION app.comment_edited() TO taskpro_app;
GRANT ALL ON FUNCTION app.comment_edited() TO taskpro_worker;


--
-- Name: FUNCTION create_project(new_key text, new_name text, new_visibility text, new_default_role text, status_names text[]); Type: ACL; Schema: app; Owner: taskpro_owner
--

REVOKE ALL ON FUNCTION app.create_project(new_key text, new_name text, new_visibility text, new_default_role text, status_names text[]) FROM PUBLIC;
GRANT ALL ON FUNCTION app.create_project(new_key text, new_name text, new_visibility text, new_default_role text, status_names text[]) TO taskpro_app;
GRANT ALL ON FUNCTION app.create_project(new_key text, new_name text, new_visibility text, new_default_role text, status_names text[]) TO taskpro_worker;


--
-- Name: FUNCTION create_workspace(new_name text, new_slug text, type_names text[]); Type: ACL; Schema: app; Owner: taskpro_owner
--

REVOKE ALL ON FUNCTION app.create_workspace(new_name text, new_slug text, type_names text[]) FROM PUBLIC;
GRANT ALL ON FUNCTION app.create_workspace(new_name text, new_slug text, type_names text[]) TO taskpro_app;
GRANT ALL ON FUNCTION app.create_workspace(new_name text, new_slug text, type_names text[]) TO taskpro_worker;
GRANT ALL ON FUNCTION app.create_workspace(new_name text, new_slug text, type_names text[]) TO taskpro_auth;


--
-- Name: FUNCTION data_to_show(project uuid, data jsonb); Type: ACL; Schema: app; Owner: taskpro_owner
--

REVOKE ALL ON FUNCTION app.data_to_show(project uuid, data jsonb) FROM PUBLIC;
GRANT ALL ON FUNCTION app.data_to_show(project uuid, data jsonb) TO taskpro_app;


--
-- Name: FUNCTION deleted_projects(); Type: ACL; Schema: app; Owner: taskpro_owner
--

REVOKE ALL ON FUNCTION app.deleted_projects() FROM PUBLIC;
GRANT ALL ON FUNCTION app.deleted_projects() TO taskpro_app;
GRANT ALL ON FUNCTION app.deleted_projects() TO taskpro_worker;


--
-- Name: FUNCTION deletion_time(); Type: ACL; Schema: app; Owner: taskpro_owner
--

REVOKE ALL ON FUNCTION app.deletion_time() FROM PUBLIC;
GRANT ALL ON FUNCTION app.deletion_time() TO taskpro_app;
GRANT ALL ON FUNCTION app.deletion_time() TO taskpro_worker;


--
-- Name: FUNCTION fixed_role(role text); Type: ACL; Schema: app; Owner: taskpro_owner
--

REVOKE ALL ON FUNCTION app.fixed_role(role text) FROM PUBLIC;
GRANT ALL ON FUNCTION app.fixed_role(role text) TO taskpro_app;
GRANT ALL ON FUNCTION app.fixed_role(role text) TO taskpro_worker;


--
-- Name: FUNCTION forget_comment(); Type: ACL; Schema: app; Owner: taskpro_owner
--

REVOKE ALL ON FUNCTION app.forget_comment() FROM PUBLIC;
GRANT ALL ON FUNCTION app.forget_comment() TO taskpro_app;
GRANT ALL ON FUNCTION app.forget_comment() TO taskpro_worker;


--
-- Name: FUNCTION forget_person(person uuid, at timestamp with time zone); Type: ACL; Schema: app; Owner: taskpro_owner
--

REVOKE ALL ON FUNCTION app.forget_person(person uuid, at timestamp with time zone) FROM PUBLIC;
GRANT ALL ON FUNCTION app.forget_person(person uuid, at timestamp with time zone) TO taskpro_auth;


--
-- Name: FUNCTION forget_task(); Type: ACL; Schema: app; Owner: taskpro_owner
--

REVOKE ALL ON FUNCTION app.forget_task() FROM PUBLIC;
GRANT ALL ON FUNCTION app.forget_task() TO taskpro_app;
GRANT ALL ON FUNCTION app.forget_task() TO taskpro_worker;


--
-- Name: FUNCTION give_role_back(); Type: ACL; Schema: app; Owner: taskpro_owner
--

REVOKE ALL ON FUNCTION app.give_role_back() FROM PUBLIC;


--
-- Name: FUNCTION guard_archived(); Type: ACL; Schema: app; Owner: taskpro_owner
--

REVOKE ALL ON FUNCTION app.guard_archived() FROM PUBLIC;
GRANT ALL ON FUNCTION app.guard_archived() TO taskpro_app;
GRANT ALL ON FUNCTION app.guard_archived() TO taskpro_worker;


--
-- Name: FUNCTION guard_change(); Type: ACL; Schema: app; Owner: taskpro_owner
--

REVOKE ALL ON FUNCTION app.guard_change() FROM PUBLIC;
GRANT ALL ON FUNCTION app.guard_change() TO taskpro_app;
GRANT ALL ON FUNCTION app.guard_change() TO taskpro_worker;


--
-- Name: FUNCTION guard_role(); Type: ACL; Schema: app; Owner: taskpro_owner
--

REVOKE ALL ON FUNCTION app.guard_role() FROM PUBLIC;


--
-- Name: FUNCTION guard_tasks(); Type: ACL; Schema: app; Owner: taskpro_owner
--

REVOKE ALL ON FUNCTION app.guard_tasks() FROM PUBLIC;
GRANT ALL ON FUNCTION app.guard_tasks() TO taskpro_app;
GRANT ALL ON FUNCTION app.guard_tasks() TO taskpro_worker;


--
-- Name: FUNCTION has_webhooks(workspace uuid); Type: ACL; Schema: app; Owner: taskpro_owner
--

REVOKE ALL ON FUNCTION app.has_webhooks(workspace uuid) FROM PUBLIC;
GRANT ALL ON FUNCTION app.has_webhooks(workspace uuid) TO taskpro_app;
GRANT ALL ON FUNCTION app.has_webhooks(workspace uuid) TO taskpro_auth;
GRANT ALL ON FUNCTION app.has_webhooks(workspace uuid) TO taskpro_worker;


--
-- Name: FUNCTION invitations_by_role(wanted uuid); Type: ACL; Schema: app; Owner: taskpro_owner
--

REVOKE ALL ON FUNCTION app.invitations_by_role(wanted uuid) FROM PUBLIC;
GRANT ALL ON FUNCTION app.invitations_by_role(wanted uuid) TO taskpro_app;


--
-- Name: FUNCTION is_full_member(); Type: ACL; Schema: app; Owner: taskpro_owner
--

REVOKE ALL ON FUNCTION app.is_full_member() FROM PUBLIC;
GRANT ALL ON FUNCTION app.is_full_member() TO taskpro_app;
GRANT ALL ON FUNCTION app.is_full_member() TO taskpro_worker;


--
-- Name: FUNCTION is_member(person uuid); Type: ACL; Schema: app; Owner: taskpro_owner
--

REVOKE ALL ON FUNCTION app.is_member(person uuid) FROM PUBLIC;
GRANT ALL ON FUNCTION app.is_member(person uuid) TO taskpro_app;
GRANT ALL ON FUNCTION app.is_member(person uuid) TO taskpro_worker;


--
-- Name: FUNCTION join_project(target uuid); Type: ACL; Schema: app; Owner: taskpro_owner
--

REVOKE ALL ON FUNCTION app.join_project(target uuid) FROM PUBLIC;
GRANT ALL ON FUNCTION app.join_project(target uuid) TO taskpro_app;
GRANT ALL ON FUNCTION app.join_project(target uuid) TO taskpro_worker;


--
-- Name: FUNCTION known_people(); Type: ACL; Schema: app; Owner: taskpro_owner
--

REVOKE ALL ON FUNCTION app.known_people() FROM PUBLIC;
GRANT ALL ON FUNCTION app.known_people() TO taskpro_app;
GRANT ALL ON FUNCTION app.known_people() TO taskpro_worker;


--
-- Name: FUNCTION leave_workspace(); Type: ACL; Schema: app; Owner: taskpro_owner
--

REVOKE ALL ON FUNCTION app.leave_workspace() FROM PUBLIC;
GRANT ALL ON FUNCTION app.leave_workspace() TO taskpro_app;
GRANT ALL ON FUNCTION app.leave_workspace() TO taskpro_worker;


--
-- Name: FUNCTION mail_wanted(settings jsonb, kind text); Type: ACL; Schema: app; Owner: taskpro_owner
--

REVOKE ALL ON FUNCTION app.mail_wanted(settings jsonb, kind text) FROM PUBLIC;
GRANT ALL ON FUNCTION app.mail_wanted(settings jsonb, kind text) TO taskpro_app;
GRANT ALL ON FUNCTION app.mail_wanted(settings jsonb, kind text) TO taskpro_worker;


--
-- Name: FUNCTION may_change_roles(kind text); Type: ACL; Schema: app; Owner: taskpro_owner
--

REVOKE ALL ON FUNCTION app.may_change_roles(kind text) FROM PUBLIC;
GRANT ALL ON FUNCTION app.may_change_roles(kind text) TO taskpro_app;


--
-- Name: FUNCTION may_create_workspace(); Type: ACL; Schema: app; Owner: taskpro_owner
--

REVOKE ALL ON FUNCTION app.may_create_workspace() FROM PUBLIC;
GRANT ALL ON FUNCTION app.may_create_workspace() TO taskpro_app;
GRANT ALL ON FUNCTION app.may_create_workspace() TO taskpro_worker;


--
-- Name: FUNCTION may_give(role text, role_id uuid); Type: ACL; Schema: app; Owner: taskpro_owner
--

REVOKE ALL ON FUNCTION app.may_give(role text, role_id uuid) FROM PUBLIC;
GRANT ALL ON FUNCTION app.may_give(role text, role_id uuid) TO taskpro_app;
GRANT ALL ON FUNCTION app.may_give(role text, role_id uuid) TO taskpro_worker;


--
-- Name: FUNCTION may_give_in(project uuid, role text, role_id uuid); Type: ACL; Schema: app; Owner: taskpro_owner
--

REVOKE ALL ON FUNCTION app.may_give_in(project uuid, role text, role_id uuid) FROM PUBLIC;
GRANT ALL ON FUNCTION app.may_give_in(project uuid, role text, role_id uuid) TO taskpro_app;
GRANT ALL ON FUNCTION app.may_give_in(project uuid, role text, role_id uuid) TO taskpro_worker;
GRANT ALL ON FUNCTION app.may_give_in(project uuid, role text, role_id uuid) TO taskpro_auth;


--
-- Name: FUNCTION may_grow(wanted uuid, allows text[]); Type: ACL; Schema: app; Owner: taskpro_owner
--

REVOKE ALL ON FUNCTION app.may_grow(wanted uuid, allows text[]) FROM PUBLIC;
GRANT ALL ON FUNCTION app.may_grow(wanted uuid, allows text[]) TO taskpro_app;


--
-- Name: FUNCTION member_after_change(); Type: ACL; Schema: app; Owner: taskpro_owner
--

REVOKE ALL ON FUNCTION app.member_after_change() FROM PUBLIC;
GRANT ALL ON FUNCTION app.member_after_change() TO taskpro_app;
GRANT ALL ON FUNCTION app.member_after_change() TO taskpro_worker;


--
-- Name: FUNCTION my_permissions(); Type: ACL; Schema: app; Owner: taskpro_owner
--

REVOKE ALL ON FUNCTION app.my_permissions() FROM PUBLIC;
GRANT ALL ON FUNCTION app.my_permissions() TO taskpro_app;
GRANT ALL ON FUNCTION app.my_permissions() TO taskpro_worker;


--
-- Name: FUNCTION my_workspaces(); Type: ACL; Schema: app; Owner: taskpro_owner
--

REVOKE ALL ON FUNCTION app.my_workspaces() FROM PUBLIC;
GRANT ALL ON FUNCTION app.my_workspaces() TO taskpro_app;
GRANT ALL ON FUNCTION app.my_workspaces() TO taskpro_worker;


--
-- Name: FUNCTION next_event_number(target uuid, how_many integer); Type: ACL; Schema: app; Owner: taskpro_owner
--

REVOKE ALL ON FUNCTION app.next_event_number(target uuid, how_many integer) FROM PUBLIC;
GRANT ALL ON FUNCTION app.next_event_number(target uuid, how_many integer) TO taskpro_app;
GRANT ALL ON FUNCTION app.next_event_number(target uuid, how_many integer) TO taskpro_worker;
GRANT ALL ON FUNCTION app.next_event_number(target uuid, how_many integer) TO taskpro_auth;


--
-- Name: FUNCTION note_deliveries(workspace uuid, first bigint, last bigint); Type: ACL; Schema: app; Owner: taskpro_owner
--

REVOKE ALL ON FUNCTION app.note_deliveries(workspace uuid, first bigint, last bigint) FROM PUBLIC;
GRANT ALL ON FUNCTION app.note_deliveries(workspace uuid, first bigint, last bigint) TO taskpro_app;
GRANT ALL ON FUNCTION app.note_deliveries(workspace uuid, first bigint, last bigint) TO taskpro_auth;
GRANT ALL ON FUNCTION app.note_deliveries(workspace uuid, first bigint, last bigint) TO taskpro_worker;


--
-- Name: FUNCTION notification_workspace(target uuid); Type: ACL; Schema: app; Owner: taskpro_owner
--

REVOKE ALL ON FUNCTION app.notification_workspace(target uuid) FROM PUBLIC;
GRANT ALL ON FUNCTION app.notification_workspace(target uuid) TO taskpro_app;
GRANT ALL ON FUNCTION app.notification_workspace(target uuid) TO taskpro_worker;


--
-- Name: FUNCTION open_invitations(person uuid); Type: ACL; Schema: app; Owner: taskpro_owner
--

REVOKE ALL ON FUNCTION app.open_invitations(person uuid) FROM PUBLIC;
GRANT ALL ON FUNCTION app.open_invitations(person uuid) TO taskpro_app;
GRANT ALL ON FUNCTION app.open_invitations(person uuid) TO taskpro_worker;


--
-- Name: FUNCTION open_invitations_in(project uuid, person uuid); Type: ACL; Schema: app; Owner: taskpro_owner
--

REVOKE ALL ON FUNCTION app.open_invitations_in(project uuid, person uuid) FROM PUBLIC;
GRANT ALL ON FUNCTION app.open_invitations_in(project uuid, person uuid) TO taskpro_app;
GRANT ALL ON FUNCTION app.open_invitations_in(project uuid, person uuid) TO taskpro_worker;


--
-- Name: FUNCTION private_projects(); Type: ACL; Schema: app; Owner: taskpro_owner
--

REVOKE ALL ON FUNCTION app.private_projects() FROM PUBLIC;
GRANT ALL ON FUNCTION app.private_projects() TO taskpro_app;
GRANT ALL ON FUNCTION app.private_projects() TO taskpro_worker;


--
-- Name: FUNCTION project_access(); Type: ACL; Schema: app; Owner: taskpro_owner
--

REVOKE ALL ON FUNCTION app.project_access() FROM PUBLIC;
GRANT ALL ON FUNCTION app.project_access() TO taskpro_app;
GRANT ALL ON FUNCTION app.project_access() TO taskpro_worker;


--
-- Name: FUNCTION project_member_after_change(); Type: ACL; Schema: app; Owner: taskpro_owner
--

REVOKE ALL ON FUNCTION app.project_member_after_change() FROM PUBLIC;
GRANT ALL ON FUNCTION app.project_member_after_change() TO taskpro_app;
GRANT ALL ON FUNCTION app.project_member_after_change() TO taskpro_worker;


--
-- Name: FUNCTION projects_with(permission text, include_archived boolean); Type: ACL; Schema: app; Owner: taskpro_owner
--

REVOKE ALL ON FUNCTION app.projects_with(permission text, include_archived boolean) FROM PUBLIC;
GRANT ALL ON FUNCTION app.projects_with(permission text, include_archived boolean) TO taskpro_app;
GRANT ALL ON FUNCTION app.projects_with(permission text, include_archived boolean) TO taskpro_worker;


--
-- Name: FUNCTION replace_project_role(old_role uuid, new_role text, new_role_id uuid); Type: ACL; Schema: app; Owner: taskpro_owner
--

REVOKE ALL ON FUNCTION app.replace_project_role(old_role uuid, new_role text, new_role_id uuid) FROM PUBLIC;
GRANT ALL ON FUNCTION app.replace_project_role(old_role uuid, new_role text, new_role_id uuid) TO taskpro_app;


--
-- Name: FUNCTION replace_webhook_secret(target uuid, new_secret bytea); Type: ACL; Schema: app; Owner: taskpro_owner
--

REVOKE ALL ON FUNCTION app.replace_webhook_secret(target uuid, new_secret bytea) FROM PUBLIC;
GRANT ALL ON FUNCTION app.replace_webhook_secret(target uuid, new_secret bytea) TO taskpro_app;
GRANT ALL ON FUNCTION app.replace_webhook_secret(target uuid, new_secret bytea) TO taskpro_worker;


--
-- Name: FUNCTION role_after_change(); Type: ACL; Schema: app; Owner: taskpro_owner
--

REVOKE ALL ON FUNCTION app.role_after_change() FROM PUBLIC;
GRANT ALL ON FUNCTION app.role_after_change() TO taskpro_app;
GRANT ALL ON FUNCTION app.role_after_change() TO taskpro_worker;


--
-- Name: FUNCTION role_holders(wanted uuid); Type: ACL; Schema: app; Owner: taskpro_owner
--

REVOKE ALL ON FUNCTION app.role_holders(wanted uuid) FROM PUBLIC;
GRANT ALL ON FUNCTION app.role_holders(wanted uuid) TO taskpro_app;


--
-- Name: FUNCTION role_use(); Type: ACL; Schema: app; Owner: taskpro_owner
--

REVOKE ALL ON FUNCTION app.role_use() FROM PUBLIC;
GRANT ALL ON FUNCTION app.role_use() TO taskpro_app;


--
-- Name: FUNCTION search_tasks(wanted tsquery, max_rows integer, only_project uuid, only_category text, only_assignee uuid); Type: ACL; Schema: app; Owner: taskpro_owner
--

REVOKE ALL ON FUNCTION app.search_tasks(wanted tsquery, max_rows integer, only_project uuid, only_category text, only_assignee uuid) FROM PUBLIC;
GRANT ALL ON FUNCTION app.search_tasks(wanted tsquery, max_rows integer, only_project uuid, only_category text, only_assignee uuid) TO taskpro_app;
GRANT ALL ON FUNCTION app.search_tasks(wanted tsquery, max_rows integer, only_project uuid, only_category text, only_assignee uuid) TO taskpro_worker;


--
-- Name: FUNCTION take_event_numbers(target uuid, how_many integer); Type: ACL; Schema: app; Owner: taskpro_owner
--

REVOKE ALL ON FUNCTION app.take_event_numbers(target uuid, how_many integer) FROM PUBLIC;
GRANT ALL ON FUNCTION app.take_event_numbers(target uuid, how_many integer) TO taskpro_app;
GRANT ALL ON FUNCTION app.take_event_numbers(target uuid, how_many integer) TO taskpro_worker;


--
-- Name: FUNCTION take_task_numbers(target uuid, how_many integer); Type: ACL; Schema: app; Owner: taskpro_owner
--

REVOKE ALL ON FUNCTION app.take_task_numbers(target uuid, how_many integer) FROM PUBLIC;
GRANT ALL ON FUNCTION app.take_task_numbers(target uuid, how_many integer) TO taskpro_app;
GRANT ALL ON FUNCTION app.take_task_numbers(target uuid, how_many integer) TO taskpro_worker;


--
-- Name: FUNCTION task_before_write(); Type: ACL; Schema: app; Owner: taskpro_owner
--

REVOKE ALL ON FUNCTION app.task_before_write() FROM PUBLIC;
GRANT ALL ON FUNCTION app.task_before_write() TO taskpro_app;
GRANT ALL ON FUNCTION app.task_before_write() TO taskpro_worker;


--
-- Name: FUNCTION user_id(); Type: ACL; Schema: app; Owner: taskpro_owner
--

REVOKE ALL ON FUNCTION app.user_id() FROM PUBLIC;
GRANT ALL ON FUNCTION app.user_id() TO taskpro_app;
GRANT ALL ON FUNCTION app.user_id() TO taskpro_worker;
GRANT ALL ON FUNCTION app.user_id() TO taskpro_auth;


--
-- Name: TABLE events; Type: ACL; Schema: public; Owner: taskpro_owner
--

GRANT INSERT ON TABLE public.events TO taskpro_auth;
GRANT SELECT,INSERT,DELETE ON TABLE public.events TO taskpro_worker;


--
-- Name: COLUMN events.workspace_id; Type: ACL; Schema: public; Owner: taskpro_owner
--

GRANT SELECT(workspace_id),INSERT(workspace_id) ON TABLE public.events TO taskpro_app;


--
-- Name: COLUMN events.seq; Type: ACL; Schema: public; Owner: taskpro_owner
--

GRANT SELECT(seq),INSERT(seq) ON TABLE public.events TO taskpro_app;


--
-- Name: COLUMN events.created_at; Type: ACL; Schema: public; Owner: taskpro_owner
--

GRANT SELECT(created_at) ON TABLE public.events TO taskpro_app;


--
-- Name: COLUMN events.kind; Type: ACL; Schema: public; Owner: taskpro_owner
--

GRANT SELECT(kind),INSERT(kind) ON TABLE public.events TO taskpro_app;


--
-- Name: COLUMN events.audience; Type: ACL; Schema: public; Owner: taskpro_owner
--

GRANT SELECT(audience),INSERT(audience) ON TABLE public.events TO taskpro_app;


--
-- Name: COLUMN events.is_audit; Type: ACL; Schema: public; Owner: taskpro_owner
--

GRANT SELECT(is_audit),INSERT(is_audit) ON TABLE public.events TO taskpro_app;


--
-- Name: COLUMN events.project_id; Type: ACL; Schema: public; Owner: taskpro_owner
--

GRANT SELECT(project_id),INSERT(project_id) ON TABLE public.events TO taskpro_app;


--
-- Name: COLUMN events.task_id; Type: ACL; Schema: public; Owner: taskpro_owner
--

GRANT SELECT(task_id),INSERT(task_id) ON TABLE public.events TO taskpro_app;


--
-- Name: COLUMN events.person_id; Type: ACL; Schema: public; Owner: taskpro_owner
--

GRANT SELECT(person_id),INSERT(person_id) ON TABLE public.events TO taskpro_app;


--
-- Name: COLUMN events.actor_id; Type: ACL; Schema: public; Owner: taskpro_owner
--

GRANT SELECT(actor_id),INSERT(actor_id) ON TABLE public.events TO taskpro_app;


--
-- Name: COLUMN events.via; Type: ACL; Schema: public; Owner: taskpro_owner
--

GRANT SELECT(via),INSERT(via) ON TABLE public.events TO taskpro_app;


--
-- Name: COLUMN events.subject_id; Type: ACL; Schema: public; Owner: taskpro_owner
--

GRANT SELECT(subject_id),INSERT(subject_id) ON TABLE public.events TO taskpro_app;


--
-- Name: COLUMN events.subject_version; Type: ACL; Schema: public; Owner: taskpro_owner
--

GRANT SELECT(subject_version),INSERT(subject_version) ON TABLE public.events TO taskpro_app;


--
-- Name: COLUMN events.data; Type: ACL; Schema: public; Owner: taskpro_owner
--

GRANT SELECT(data),INSERT(data) ON TABLE public.events TO taskpro_app;


--
-- Name: COLUMN events.request_id; Type: ACL; Schema: public; Owner: taskpro_owner
--

GRANT SELECT(request_id),INSERT(request_id) ON TABLE public.events TO taskpro_app;


--
-- Name: COLUMN events.ip; Type: ACL; Schema: public; Owner: taskpro_owner
--

GRANT INSERT(ip) ON TABLE public.events TO taskpro_app;
GRANT UPDATE(ip) ON TABLE public.events TO taskpro_worker;


--
-- Name: FUNCTION webhook_hears(hook uuid, hook_project uuid, e public.events); Type: ACL; Schema: app; Owner: taskpro_owner
--

REVOKE ALL ON FUNCTION app.webhook_hears(hook uuid, hook_project uuid, e public.events) FROM PUBLIC;
GRANT ALL ON FUNCTION app.webhook_hears(hook uuid, hook_project uuid, e public.events) TO taskpro_worker;


--
-- Name: FUNCTION webhook_sees(hook_project uuid, project uuid); Type: ACL; Schema: app; Owner: taskpro_owner
--

REVOKE ALL ON FUNCTION app.webhook_sees(hook_project uuid, project uuid) FROM PUBLIC;
GRANT ALL ON FUNCTION app.webhook_sees(hook_project uuid, project uuid) TO taskpro_worker;


--
-- Name: FUNCTION workspace_id(); Type: ACL; Schema: app; Owner: taskpro_owner
--

REVOKE ALL ON FUNCTION app.workspace_id() FROM PUBLIC;
GRANT ALL ON FUNCTION app.workspace_id() TO taskpro_app;
GRANT ALL ON FUNCTION app.workspace_id() TO taskpro_worker;
GRANT ALL ON FUNCTION app.workspace_id() TO taskpro_auth;


--
-- Name: FUNCTION workspace_sizes(); Type: ACL; Schema: app; Owner: taskpro_owner
--

REVOKE ALL ON FUNCTION app.workspace_sizes() FROM PUBLIC;
GRANT ALL ON FUNCTION app.workspace_sizes() TO taskpro_app;
GRANT ALL ON FUNCTION app.workspace_sizes() TO taskpro_worker;
GRANT ALL ON FUNCTION app.workspace_sizes() TO taskpro_auth;


--
-- Name: TABLE api_tokens; Type: ACL; Schema: auth; Owner: taskpro_owner
--

GRANT SELECT,INSERT,DELETE,UPDATE ON TABLE auth.api_tokens TO taskpro_auth;


--
-- Name: TABLE auth_codes; Type: ACL; Schema: auth; Owner: taskpro_owner
--

GRANT SELECT,INSERT,DELETE,UPDATE ON TABLE auth.auth_codes TO taskpro_auth;
GRANT SELECT,DELETE ON TABLE auth.auth_codes TO taskpro_worker;


--
-- Name: TABLE devices; Type: ACL; Schema: auth; Owner: taskpro_owner
--

GRANT SELECT,INSERT,DELETE,UPDATE ON TABLE auth.devices TO taskpro_auth;
GRANT SELECT,DELETE,UPDATE ON TABLE auth.devices TO taskpro_worker;


--
-- Name: TABLE email_tokens; Type: ACL; Schema: auth; Owner: taskpro_owner
--

GRANT SELECT,INSERT,DELETE,UPDATE ON TABLE auth.email_tokens TO taskpro_auth;
GRANT SELECT,DELETE ON TABLE auth.email_tokens TO taskpro_worker;


--
-- Name: TABLE identity_providers; Type: ACL; Schema: auth; Owner: taskpro_owner
--

GRANT SELECT,INSERT,DELETE,UPDATE ON TABLE auth.identity_providers TO taskpro_auth;


--
-- Name: TABLE instance_settings; Type: ACL; Schema: auth; Owner: taskpro_owner
--

GRANT SELECT,INSERT,DELETE,UPDATE ON TABLE auth.instance_settings TO taskpro_auth;
GRANT SELECT ON TABLE auth.instance_settings TO taskpro_worker;


--
-- Name: TABLE lost_contents; Type: ACL; Schema: auth; Owner: taskpro_owner
--

GRANT SELECT,INSERT,DELETE ON TABLE auth.lost_contents TO taskpro_worker;


--
-- Name: TABLE recovery_codes; Type: ACL; Schema: auth; Owner: taskpro_owner
--

GRANT SELECT,INSERT,DELETE,UPDATE ON TABLE auth.recovery_codes TO taskpro_auth;


--
-- Name: TABLE refresh_tokens; Type: ACL; Schema: auth; Owner: taskpro_owner
--

GRANT SELECT,INSERT,DELETE,UPDATE ON TABLE auth.refresh_tokens TO taskpro_auth;
GRANT SELECT,DELETE ON TABLE auth.refresh_tokens TO taskpro_worker;


--
-- Name: TABLE security_events; Type: ACL; Schema: auth; Owner: taskpro_owner
--

GRANT SELECT,INSERT,DELETE,UPDATE ON TABLE auth.security_events TO taskpro_auth;
GRANT SELECT,DELETE ON TABLE auth.security_events TO taskpro_worker;


--
-- Name: TABLE sessions; Type: ACL; Schema: auth; Owner: taskpro_owner
--

GRANT SELECT,INSERT,DELETE,UPDATE ON TABLE auth.sessions TO taskpro_auth;
GRANT DELETE ON TABLE auth.sessions TO taskpro_worker;


--
-- Name: COLUMN sessions.id; Type: ACL; Schema: auth; Owner: taskpro_owner
--

GRANT SELECT(id) ON TABLE auth.sessions TO taskpro_worker;


--
-- Name: COLUMN sessions.user_id; Type: ACL; Schema: auth; Owner: taskpro_owner
--

GRANT SELECT(user_id) ON TABLE auth.sessions TO taskpro_worker;


--
-- Name: COLUMN sessions.token_expires_at; Type: ACL; Schema: auth; Owner: taskpro_owner
--

GRANT SELECT(token_expires_at) ON TABLE auth.sessions TO taskpro_worker;


--
-- Name: COLUMN sessions.expires_at; Type: ACL; Schema: auth; Owner: taskpro_owner
--

GRANT SELECT(expires_at) ON TABLE auth.sessions TO taskpro_worker;


--
-- Name: COLUMN sessions.ended_at; Type: ACL; Schema: auth; Owner: taskpro_owner
--

GRANT SELECT(ended_at) ON TABLE auth.sessions TO taskpro_worker;


--
-- Name: TABLE throttles; Type: ACL; Schema: auth; Owner: taskpro_owner
--

GRANT SELECT,INSERT,DELETE,UPDATE ON TABLE auth.throttles TO taskpro_auth;
GRANT SELECT,DELETE ON TABLE auth.throttles TO taskpro_worker;


--
-- Name: TABLE totp; Type: ACL; Schema: auth; Owner: taskpro_owner
--

GRANT SELECT,INSERT,DELETE,UPDATE ON TABLE auth.totp TO taskpro_auth;


--
-- Name: TABLE user_identities; Type: ACL; Schema: auth; Owner: taskpro_owner
--

GRANT SELECT,INSERT,DELETE,UPDATE ON TABLE auth.user_identities TO taskpro_auth;


--
-- Name: TABLE users; Type: ACL; Schema: auth; Owner: taskpro_owner
--

GRANT SELECT,INSERT,DELETE,UPDATE ON TABLE auth.users TO taskpro_auth;


--
-- Name: COLUMN users.id; Type: ACL; Schema: auth; Owner: taskpro_owner
--

GRANT SELECT(id) ON TABLE auth.users TO taskpro_worker;


--
-- Name: COLUMN users.email; Type: ACL; Schema: auth; Owner: taskpro_owner
--

GRANT SELECT(email) ON TABLE auth.users TO taskpro_worker;


--
-- Name: COLUMN users.name; Type: ACL; Schema: auth; Owner: taskpro_owner
--

GRANT SELECT(name) ON TABLE auth.users TO taskpro_worker;


--
-- Name: COLUMN users.locale; Type: ACL; Schema: auth; Owner: taskpro_owner
--

GRANT SELECT(locale) ON TABLE auth.users TO taskpro_worker;


--
-- Name: COLUMN users.timezone; Type: ACL; Schema: auth; Owner: taskpro_owner
--

GRANT SELECT(timezone) ON TABLE auth.users TO taskpro_worker;


--
-- Name: COLUMN users.avatar_key; Type: ACL; Schema: auth; Owner: taskpro_owner
--

GRANT SELECT(avatar_key) ON TABLE auth.users TO taskpro_worker;


--
-- Name: COLUMN users.is_instance_admin; Type: ACL; Schema: auth; Owner: taskpro_owner
--

GRANT SELECT(is_instance_admin) ON TABLE auth.users TO taskpro_worker;


--
-- Name: COLUMN users.deactivated_at; Type: ACL; Schema: auth; Owner: taskpro_owner
--

GRANT SELECT(deactivated_at) ON TABLE auth.users TO taskpro_worker;


--
-- Name: COLUMN users.deleted_at; Type: ACL; Schema: auth; Owner: taskpro_owner
--

GRANT SELECT(deleted_at) ON TABLE auth.users TO taskpro_worker;


--
-- Name: TABLE comments; Type: ACL; Schema: public; Owner: taskpro_owner
--

GRANT SELECT,DELETE ON TABLE public.comments TO taskpro_app;
GRANT SELECT,INSERT,DELETE,UPDATE ON TABLE public.comments TO taskpro_worker;


--
-- Name: COLUMN comments.id; Type: ACL; Schema: public; Owner: taskpro_owner
--

GRANT INSERT(id) ON TABLE public.comments TO taskpro_app;


--
-- Name: COLUMN comments.workspace_id; Type: ACL; Schema: public; Owner: taskpro_owner
--

GRANT INSERT(workspace_id) ON TABLE public.comments TO taskpro_app;


--
-- Name: COLUMN comments.project_id; Type: ACL; Schema: public; Owner: taskpro_owner
--

GRANT INSERT(project_id) ON TABLE public.comments TO taskpro_app;


--
-- Name: COLUMN comments.task_id; Type: ACL; Schema: public; Owner: taskpro_owner
--

GRANT INSERT(task_id) ON TABLE public.comments TO taskpro_app;


--
-- Name: COLUMN comments.author_id; Type: ACL; Schema: public; Owner: taskpro_owner
--

GRANT INSERT(author_id) ON TABLE public.comments TO taskpro_app;


--
-- Name: COLUMN comments.body; Type: ACL; Schema: public; Owner: taskpro_owner
--

GRANT INSERT(body),UPDATE(body) ON TABLE public.comments TO taskpro_app;


--
-- Name: TABLE custom_fields; Type: ACL; Schema: public; Owner: taskpro_owner
--

GRANT SELECT,INSERT,UPDATE ON TABLE public.custom_fields TO taskpro_app;
GRANT SELECT,INSERT,DELETE,UPDATE ON TABLE public.custom_fields TO taskpro_worker;


--
-- Name: TABLE exports; Type: ACL; Schema: public; Owner: taskpro_owner
--

GRANT SELECT ON TABLE public.exports TO taskpro_app;
GRANT SELECT,INSERT,DELETE,UPDATE ON TABLE public.exports TO taskpro_worker;


--
-- Name: COLUMN exports.workspace_id; Type: ACL; Schema: public; Owner: taskpro_owner
--

GRANT INSERT(workspace_id) ON TABLE public.exports TO taskpro_app;


--
-- Name: COLUMN exports.user_id; Type: ACL; Schema: public; Owner: taskpro_owner
--

GRANT INSERT(user_id) ON TABLE public.exports TO taskpro_app;


--
-- Name: COLUMN exports.kind; Type: ACL; Schema: public; Owner: taskpro_owner
--

GRANT INSERT(kind) ON TABLE public.exports TO taskpro_app;


--
-- Name: COLUMN exports.project_id; Type: ACL; Schema: public; Owner: taskpro_owner
--

GRANT INSERT(project_id) ON TABLE public.exports TO taskpro_app;


--
-- Name: TABLE files; Type: ACL; Schema: public; Owner: taskpro_owner
--

GRANT SELECT ON TABLE public.files TO taskpro_app;
GRANT SELECT,INSERT,DELETE,UPDATE ON TABLE public.files TO taskpro_worker;


--
-- Name: COLUMN files.id; Type: ACL; Schema: public; Owner: taskpro_owner
--

GRANT INSERT(id) ON TABLE public.files TO taskpro_app;


--
-- Name: COLUMN files.workspace_id; Type: ACL; Schema: public; Owner: taskpro_owner
--

GRANT INSERT(workspace_id) ON TABLE public.files TO taskpro_app;


--
-- Name: COLUMN files.project_id; Type: ACL; Schema: public; Owner: taskpro_owner
--

GRANT INSERT(project_id),UPDATE(project_id) ON TABLE public.files TO taskpro_app;


--
-- Name: COLUMN files.task_id; Type: ACL; Schema: public; Owner: taskpro_owner
--

GRANT INSERT(task_id),UPDATE(task_id) ON TABLE public.files TO taskpro_app;


--
-- Name: COLUMN files.comment_id; Type: ACL; Schema: public; Owner: taskpro_owner
--

GRANT INSERT(comment_id),UPDATE(comment_id) ON TABLE public.files TO taskpro_app;


--
-- Name: COLUMN files.uploaded_by; Type: ACL; Schema: public; Owner: taskpro_owner
--

GRANT INSERT(uploaded_by) ON TABLE public.files TO taskpro_app;


--
-- Name: COLUMN files.name; Type: ACL; Schema: public; Owner: taskpro_owner
--

GRANT INSERT(name) ON TABLE public.files TO taskpro_app;


--
-- Name: COLUMN files.content_type; Type: ACL; Schema: public; Owner: taskpro_owner
--

GRANT INSERT(content_type) ON TABLE public.files TO taskpro_app;


--
-- Name: COLUMN files.size_bytes; Type: ACL; Schema: public; Owner: taskpro_owner
--

GRANT INSERT(size_bytes) ON TABLE public.files TO taskpro_app;


--
-- Name: COLUMN files.sha256; Type: ACL; Schema: public; Owner: taskpro_owner
--

GRANT INSERT(sha256) ON TABLE public.files TO taskpro_app;


--
-- Name: COLUMN files.storage_key; Type: ACL; Schema: public; Owner: taskpro_owner
--

GRANT INSERT(storage_key) ON TABLE public.files TO taskpro_app;


--
-- Name: COLUMN files.width; Type: ACL; Schema: public; Owner: taskpro_owner
--

GRANT INSERT(width) ON TABLE public.files TO taskpro_app;


--
-- Name: COLUMN files.height; Type: ACL; Schema: public; Owner: taskpro_owner
--

GRANT INSERT(height) ON TABLE public.files TO taskpro_app;


--
-- Name: COLUMN files.deleted_at; Type: ACL; Schema: public; Owner: taskpro_owner
--

GRANT UPDATE(deleted_at) ON TABLE public.files TO taskpro_app;


--
-- Name: COLUMN files.turning; Type: ACL; Schema: public; Owner: taskpro_owner
--

GRANT INSERT(turning) ON TABLE public.files TO taskpro_app;


--
-- Name: TABLE goose_db_version; Type: ACL; Schema: public; Owner: taskpro_owner
--

GRANT SELECT ON TABLE public.goose_db_version TO taskpro_worker;


--
-- Name: TABLE idempotency_keys; Type: ACL; Schema: public; Owner: taskpro_owner
--

GRANT SELECT,INSERT,DELETE,UPDATE ON TABLE public.idempotency_keys TO taskpro_app;
GRANT SELECT,INSERT,DELETE,UPDATE ON TABLE public.idempotency_keys TO taskpro_worker;


--
-- Name: TABLE import_items; Type: ACL; Schema: public; Owner: taskpro_owner
--

GRANT SELECT ON TABLE public.import_items TO taskpro_app;
GRANT SELECT,INSERT,DELETE,UPDATE ON TABLE public.import_items TO taskpro_worker;


--
-- Name: TABLE imports; Type: ACL; Schema: public; Owner: taskpro_owner
--

GRANT SELECT,INSERT,DELETE,UPDATE ON TABLE public.imports TO taskpro_worker;


--
-- Name: COLUMN imports.id; Type: ACL; Schema: public; Owner: taskpro_owner
--

GRANT SELECT(id) ON TABLE public.imports TO taskpro_app;


--
-- Name: COLUMN imports.workspace_id; Type: ACL; Schema: public; Owner: taskpro_owner
--

GRANT SELECT(workspace_id),INSERT(workspace_id) ON TABLE public.imports TO taskpro_app;


--
-- Name: COLUMN imports.source; Type: ACL; Schema: public; Owner: taskpro_owner
--

GRANT SELECT(source),INSERT(source) ON TABLE public.imports TO taskpro_app;


--
-- Name: COLUMN imports.state; Type: ACL; Schema: public; Owner: taskpro_owner
--

GRANT SELECT(state),UPDATE(state) ON TABLE public.imports TO taskpro_app;


--
-- Name: COLUMN imports.options; Type: ACL; Schema: public; Owner: taskpro_owner
--

GRANT SELECT(options),INSERT(options),UPDATE(options) ON TABLE public.imports TO taskpro_app;


--
-- Name: COLUMN imports.mapping; Type: ACL; Schema: public; Owner: taskpro_owner
--

GRANT SELECT(mapping),INSERT(mapping),UPDATE(mapping) ON TABLE public.imports TO taskpro_app;


--
-- Name: COLUMN imports.credentials_sealed; Type: ACL; Schema: public; Owner: taskpro_owner
--

GRANT INSERT(credentials_sealed),UPDATE(credentials_sealed) ON TABLE public.imports TO taskpro_app;


--
-- Name: COLUMN imports.total; Type: ACL; Schema: public; Owner: taskpro_owner
--

GRANT SELECT(total),UPDATE(total) ON TABLE public.imports TO taskpro_app;


--
-- Name: COLUMN imports.done; Type: ACL; Schema: public; Owner: taskpro_owner
--

GRANT SELECT(done),UPDATE(done) ON TABLE public.imports TO taskpro_app;


--
-- Name: COLUMN imports.failed; Type: ACL; Schema: public; Owner: taskpro_owner
--

GRANT SELECT(failed),UPDATE(failed) ON TABLE public.imports TO taskpro_app;


--
-- Name: COLUMN imports.created_by; Type: ACL; Schema: public; Owner: taskpro_owner
--

GRANT SELECT(created_by),INSERT(created_by) ON TABLE public.imports TO taskpro_app;


--
-- Name: COLUMN imports.created_at; Type: ACL; Schema: public; Owner: taskpro_owner
--

GRANT SELECT(created_at) ON TABLE public.imports TO taskpro_app;


--
-- Name: COLUMN imports.finished_at; Type: ACL; Schema: public; Owner: taskpro_owner
--

GRANT SELECT(finished_at) ON TABLE public.imports TO taskpro_app;


--
-- Name: COLUMN imports.file_name; Type: ACL; Schema: public; Owner: taskpro_owner
--

GRANT SELECT(file_name),INSERT(file_name),UPDATE(file_name) ON TABLE public.imports TO taskpro_app;


--
-- Name: COLUMN imports.content_key; Type: ACL; Schema: public; Owner: taskpro_owner
--

GRANT SELECT(content_key),INSERT(content_key),UPDATE(content_key) ON TABLE public.imports TO taskpro_app;


--
-- Name: COLUMN imports.found; Type: ACL; Schema: public; Owner: taskpro_owner
--

GRANT SELECT(found),UPDATE(found) ON TABLE public.imports TO taskpro_app;


--
-- Name: COLUMN imports.result; Type: ACL; Schema: public; Owner: taskpro_owner
--

GRANT SELECT(result),UPDATE(result) ON TABLE public.imports TO taskpro_app;


--
-- Name: COLUMN imports.problem; Type: ACL; Schema: public; Owner: taskpro_owner
--

GRANT SELECT(problem),UPDATE(problem) ON TABLE public.imports TO taskpro_app;


--
-- Name: COLUMN imports.is_trial; Type: ACL; Schema: public; Owner: taskpro_owner
--

GRANT SELECT(is_trial),UPDATE(is_trial) ON TABLE public.imports TO taskpro_app;


--
-- Name: COLUMN imports.has_secret; Type: ACL; Schema: public; Owner: taskpro_owner
--

GRANT SELECT(has_secret) ON TABLE public.imports TO taskpro_app;


--
-- Name: COLUMN imports.run; Type: ACL; Schema: public; Owner: taskpro_owner
--

GRANT SELECT(run),UPDATE(run) ON TABLE public.imports TO taskpro_app;


--
-- Name: COLUMN imports.stalls; Type: ACL; Schema: public; Owner: taskpro_owner
--

GRANT UPDATE(stalls) ON TABLE public.imports TO taskpro_app;


--
-- Name: COLUMN imports.beat_at; Type: ACL; Schema: public; Owner: taskpro_owner
--

GRANT SELECT(beat_at),UPDATE(beat_at) ON TABLE public.imports TO taskpro_app;


--
-- Name: TABLE invitations; Type: ACL; Schema: public; Owner: taskpro_owner
--

GRANT SELECT,INSERT ON TABLE public.invitations TO taskpro_app;
GRANT SELECT,UPDATE ON TABLE public.invitations TO taskpro_auth;
GRANT SELECT,INSERT,DELETE,UPDATE ON TABLE public.invitations TO taskpro_worker;


--
-- Name: COLUMN invitations.last_sent_at; Type: ACL; Schema: public; Owner: taskpro_owner
--

GRANT UPDATE(last_sent_at) ON TABLE public.invitations TO taskpro_app;


--
-- Name: COLUMN invitations.expires_at; Type: ACL; Schema: public; Owner: taskpro_owner
--

GRANT UPDATE(expires_at) ON TABLE public.invitations TO taskpro_app;


--
-- Name: COLUMN invitations.cancelled_at; Type: ACL; Schema: public; Owner: taskpro_owner
--

GRANT UPDATE(cancelled_at) ON TABLE public.invitations TO taskpro_app;


--
-- Name: TABLE labels; Type: ACL; Schema: public; Owner: taskpro_owner
--

GRANT SELECT,INSERT,DELETE,UPDATE ON TABLE public.labels TO taskpro_app;
GRANT SELECT,INSERT,DELETE,UPDATE ON TABLE public.labels TO taskpro_worker;


--
-- Name: TABLE notification_settings; Type: ACL; Schema: public; Owner: taskpro_owner
--

GRANT SELECT,INSERT,DELETE,UPDATE ON TABLE public.notification_settings TO taskpro_app;
GRANT SELECT,INSERT,DELETE,UPDATE ON TABLE public.notification_settings TO taskpro_worker;


--
-- Name: TABLE notifications; Type: ACL; Schema: public; Owner: taskpro_owner
--

GRANT SELECT ON TABLE public.notifications TO taskpro_app;
GRANT SELECT,INSERT,DELETE,UPDATE ON TABLE public.notifications TO taskpro_worker;


--
-- Name: COLUMN notifications.read_at; Type: ACL; Schema: public; Owner: taskpro_owner
--

GRANT UPDATE(read_at) ON TABLE public.notifications TO taskpro_app;


--
-- Name: TABLE workspace_members; Type: ACL; Schema: public; Owner: taskpro_owner
--

GRANT SELECT ON TABLE public.workspace_members TO taskpro_app;
GRANT SELECT,INSERT,UPDATE ON TABLE public.workspace_members TO taskpro_auth;
GRANT SELECT,INSERT,DELETE,UPDATE ON TABLE public.workspace_members TO taskpro_worker;


--
-- Name: COLUMN workspace_members.role; Type: ACL; Schema: public; Owner: taskpro_owner
--

GRANT UPDATE(role) ON TABLE public.workspace_members TO taskpro_app;


--
-- Name: COLUMN workspace_members.role_id; Type: ACL; Schema: public; Owner: taskpro_owner
--

GRANT UPDATE(role_id) ON TABLE public.workspace_members TO taskpro_app;


--
-- Name: COLUMN workspace_members.removed_at; Type: ACL; Schema: public; Owner: taskpro_owner
--

GRANT UPDATE(removed_at) ON TABLE public.workspace_members TO taskpro_app;


--
-- Name: TABLE people; Type: ACL; Schema: public; Owner: taskpro_owner
--

GRANT SELECT ON TABLE public.people TO taskpro_app;
GRANT SELECT,INSERT,DELETE,UPDATE ON TABLE public.people TO taskpro_worker;


--
-- Name: TABLE project_fields; Type: ACL; Schema: public; Owner: taskpro_owner
--

GRANT SELECT,INSERT,DELETE,UPDATE ON TABLE public.project_fields TO taskpro_app;
GRANT SELECT,INSERT,DELETE,UPDATE ON TABLE public.project_fields TO taskpro_worker;


--
-- Name: TABLE project_members; Type: ACL; Schema: public; Owner: taskpro_owner
--

GRANT SELECT,INSERT,DELETE ON TABLE public.project_members TO taskpro_app;
GRANT INSERT ON TABLE public.project_members TO taskpro_auth;
GRANT SELECT,INSERT,DELETE,UPDATE ON TABLE public.project_members TO taskpro_worker;


--
-- Name: COLUMN project_members.role; Type: ACL; Schema: public; Owner: taskpro_owner
--

GRANT UPDATE(role) ON TABLE public.project_members TO taskpro_app;


--
-- Name: COLUMN project_members.role_id; Type: ACL; Schema: public; Owner: taskpro_owner
--

GRANT UPDATE(role_id) ON TABLE public.project_members TO taskpro_app;


--
-- Name: TABLE projects; Type: ACL; Schema: public; Owner: taskpro_owner
--

GRANT SELECT ON TABLE public.projects TO taskpro_app;
GRANT SELECT ON TABLE public.projects TO taskpro_auth;
GRANT SELECT,INSERT,DELETE,UPDATE ON TABLE public.projects TO taskpro_worker;


--
-- Name: COLUMN projects.name; Type: ACL; Schema: public; Owner: taskpro_owner
--

GRANT UPDATE(name) ON TABLE public.projects TO taskpro_app;


--
-- Name: COLUMN projects.description; Type: ACL; Schema: public; Owner: taskpro_owner
--

GRANT UPDATE(description) ON TABLE public.projects TO taskpro_app;


--
-- Name: COLUMN projects.visibility; Type: ACL; Schema: public; Owner: taskpro_owner
--

GRANT UPDATE(visibility) ON TABLE public.projects TO taskpro_app;


--
-- Name: COLUMN projects.default_role; Type: ACL; Schema: public; Owner: taskpro_owner
--

GRANT UPDATE(default_role) ON TABLE public.projects TO taskpro_app;


--
-- Name: COLUMN projects.updated_at; Type: ACL; Schema: public; Owner: taskpro_owner
--

GRANT UPDATE(updated_at) ON TABLE public.projects TO taskpro_app;


--
-- Name: COLUMN projects.archived_at; Type: ACL; Schema: public; Owner: taskpro_owner
--

GRANT UPDATE(archived_at) ON TABLE public.projects TO taskpro_app;


--
-- Name: COLUMN projects.deleted_at; Type: ACL; Schema: public; Owner: taskpro_owner
--

GRANT UPDATE(deleted_at) ON TABLE public.projects TO taskpro_app;


--
-- Name: TABLE roles; Type: ACL; Schema: public; Owner: taskpro_owner
--

GRANT SELECT,INSERT,DELETE,UPDATE ON TABLE public.roles TO taskpro_app;
GRANT SELECT ON TABLE public.roles TO taskpro_auth;
GRANT SELECT,INSERT,DELETE,UPDATE ON TABLE public.roles TO taskpro_worker;


--
-- Name: TABLE statuses; Type: ACL; Schema: public; Owner: taskpro_owner
--

GRANT SELECT,INSERT,DELETE,UPDATE ON TABLE public.statuses TO taskpro_app;
GRANT SELECT,INSERT,DELETE,UPDATE ON TABLE public.statuses TO taskpro_worker;


--
-- Name: TABLE task_aliases; Type: ACL; Schema: public; Owner: taskpro_owner
--

GRANT SELECT,INSERT ON TABLE public.task_aliases TO taskpro_app;
GRANT SELECT,INSERT,DELETE,UPDATE ON TABLE public.task_aliases TO taskpro_worker;


--
-- Name: TABLE task_labels; Type: ACL; Schema: public; Owner: taskpro_owner
--

GRANT SELECT,INSERT,DELETE ON TABLE public.task_labels TO taskpro_app;
GRANT SELECT,INSERT,DELETE,UPDATE ON TABLE public.task_labels TO taskpro_worker;


--
-- Name: TABLE task_links; Type: ACL; Schema: public; Owner: taskpro_owner
--

GRANT SELECT,INSERT,DELETE ON TABLE public.task_links TO taskpro_app;
GRANT SELECT,INSERT,DELETE,UPDATE ON TABLE public.task_links TO taskpro_worker;


--
-- Name: TABLE task_types; Type: ACL; Schema: public; Owner: taskpro_owner
--

GRANT SELECT,INSERT,UPDATE ON TABLE public.task_types TO taskpro_app;
GRANT SELECT,INSERT,DELETE,UPDATE ON TABLE public.task_types TO taskpro_worker;


--
-- Name: TABLE task_watchers; Type: ACL; Schema: public; Owner: taskpro_owner
--

GRANT SELECT,INSERT ON TABLE public.task_watchers TO taskpro_app;
GRANT SELECT,INSERT,DELETE,UPDATE ON TABLE public.task_watchers TO taskpro_worker;


--
-- Name: COLUMN task_watchers.stopped; Type: ACL; Schema: public; Owner: taskpro_owner
--

GRANT UPDATE(stopped) ON TABLE public.task_watchers TO taskpro_app;


--
-- Name: TABLE tasks; Type: ACL; Schema: public; Owner: taskpro_owner
--

GRANT SELECT ON TABLE public.tasks TO taskpro_app;
GRANT SELECT,INSERT,DELETE,UPDATE ON TABLE public.tasks TO taskpro_worker;


--
-- Name: COLUMN tasks.id; Type: ACL; Schema: public; Owner: taskpro_owner
--

GRANT INSERT(id) ON TABLE public.tasks TO taskpro_app;


--
-- Name: COLUMN tasks.workspace_id; Type: ACL; Schema: public; Owner: taskpro_owner
--

GRANT INSERT(workspace_id) ON TABLE public.tasks TO taskpro_app;


--
-- Name: COLUMN tasks.project_id; Type: ACL; Schema: public; Owner: taskpro_owner
--

GRANT INSERT(project_id),UPDATE(project_id) ON TABLE public.tasks TO taskpro_app;


--
-- Name: COLUMN tasks.number; Type: ACL; Schema: public; Owner: taskpro_owner
--

GRANT INSERT(number),UPDATE(number) ON TABLE public.tasks TO taskpro_app;


--
-- Name: COLUMN tasks.type_id; Type: ACL; Schema: public; Owner: taskpro_owner
--

GRANT INSERT(type_id),UPDATE(type_id) ON TABLE public.tasks TO taskpro_app;


--
-- Name: COLUMN tasks.status_id; Type: ACL; Schema: public; Owner: taskpro_owner
--

GRANT INSERT(status_id),UPDATE(status_id) ON TABLE public.tasks TO taskpro_app;


--
-- Name: COLUMN tasks.parent_id; Type: ACL; Schema: public; Owner: taskpro_owner
--

GRANT INSERT(parent_id),UPDATE(parent_id) ON TABLE public.tasks TO taskpro_app;


--
-- Name: COLUMN tasks.title; Type: ACL; Schema: public; Owner: taskpro_owner
--

GRANT INSERT(title),UPDATE(title) ON TABLE public.tasks TO taskpro_app;


--
-- Name: COLUMN tasks.description; Type: ACL; Schema: public; Owner: taskpro_owner
--

GRANT INSERT(description),UPDATE(description) ON TABLE public.tasks TO taskpro_app;


--
-- Name: COLUMN tasks.priority; Type: ACL; Schema: public; Owner: taskpro_owner
--

GRANT INSERT(priority),UPDATE(priority) ON TABLE public.tasks TO taskpro_app;


--
-- Name: COLUMN tasks.assignee_id; Type: ACL; Schema: public; Owner: taskpro_owner
--

GRANT INSERT(assignee_id),UPDATE(assignee_id) ON TABLE public.tasks TO taskpro_app;


--
-- Name: COLUMN tasks.start_date; Type: ACL; Schema: public; Owner: taskpro_owner
--

GRANT INSERT(start_date),UPDATE(start_date) ON TABLE public.tasks TO taskpro_app;


--
-- Name: COLUMN tasks.due_date; Type: ACL; Schema: public; Owner: taskpro_owner
--

GRANT INSERT(due_date),UPDATE(due_date) ON TABLE public.tasks TO taskpro_app;


--
-- Name: COLUMN tasks.rank; Type: ACL; Schema: public; Owner: taskpro_owner
--

GRANT INSERT(rank),UPDATE(rank) ON TABLE public.tasks TO taskpro_app;


--
-- Name: COLUMN tasks.custom; Type: ACL; Schema: public; Owner: taskpro_owner
--

GRANT INSERT(custom),UPDATE(custom) ON TABLE public.tasks TO taskpro_app;


--
-- Name: COLUMN tasks.created_by; Type: ACL; Schema: public; Owner: taskpro_owner
--

GRANT INSERT(created_by) ON TABLE public.tasks TO taskpro_app;


--
-- Name: COLUMN tasks.deleted_at; Type: ACL; Schema: public; Owner: taskpro_owner
--

GRANT UPDATE(deleted_at) ON TABLE public.tasks TO taskpro_app;


--
-- Name: COLUMN tasks.deleted_by; Type: ACL; Schema: public; Owner: taskpro_owner
--

GRANT UPDATE(deleted_by) ON TABLE public.tasks TO taskpro_app;


--
-- Name: TABLE views; Type: ACL; Schema: public; Owner: taskpro_owner
--

GRANT SELECT,INSERT,DELETE,UPDATE ON TABLE public.views TO taskpro_app;
GRANT SELECT,INSERT,DELETE,UPDATE ON TABLE public.views TO taskpro_worker;


--
-- Name: TABLE webhook_deliveries; Type: ACL; Schema: public; Owner: taskpro_owner
--

GRANT SELECT ON TABLE public.webhook_deliveries TO taskpro_app;
GRANT SELECT,INSERT,DELETE,UPDATE ON TABLE public.webhook_deliveries TO taskpro_worker;


--
-- Name: COLUMN webhook_deliveries.state; Type: ACL; Schema: public; Owner: taskpro_owner
--

GRANT UPDATE(state) ON TABLE public.webhook_deliveries TO taskpro_app;


--
-- Name: COLUMN webhook_deliveries.problem; Type: ACL; Schema: public; Owner: taskpro_owner
--

GRANT UPDATE(problem) ON TABLE public.webhook_deliveries TO taskpro_app;


--
-- Name: COLUMN webhook_deliveries.finished_at; Type: ACL; Schema: public; Owner: taskpro_owner
--

GRANT UPDATE(finished_at) ON TABLE public.webhook_deliveries TO taskpro_app;


--
-- Name: COLUMN webhook_deliveries.next_at; Type: ACL; Schema: public; Owner: taskpro_owner
--

GRANT UPDATE(next_at) ON TABLE public.webhook_deliveries TO taskpro_app;


--
-- Name: TABLE webhooks; Type: ACL; Schema: public; Owner: taskpro_owner
--

GRANT INSERT,DELETE ON TABLE public.webhooks TO taskpro_app;
GRANT SELECT,INSERT,DELETE,UPDATE ON TABLE public.webhooks TO taskpro_worker;


--
-- Name: COLUMN webhooks.id; Type: ACL; Schema: public; Owner: taskpro_owner
--

GRANT SELECT(id) ON TABLE public.webhooks TO taskpro_app;


--
-- Name: COLUMN webhooks.workspace_id; Type: ACL; Schema: public; Owner: taskpro_owner
--

GRANT SELECT(workspace_id) ON TABLE public.webhooks TO taskpro_app;


--
-- Name: COLUMN webhooks.project_id; Type: ACL; Schema: public; Owner: taskpro_owner
--

GRANT SELECT(project_id),UPDATE(project_id) ON TABLE public.webhooks TO taskpro_app;


--
-- Name: COLUMN webhooks.url; Type: ACL; Schema: public; Owner: taskpro_owner
--

GRANT SELECT(url),UPDATE(url) ON TABLE public.webhooks TO taskpro_app;


--
-- Name: COLUMN webhooks.secret_sealed; Type: ACL; Schema: public; Owner: taskpro_owner
--

GRANT UPDATE(secret_sealed) ON TABLE public.webhooks TO taskpro_app;


--
-- Name: COLUMN webhooks.event_kinds; Type: ACL; Schema: public; Owner: taskpro_owner
--

GRANT SELECT(event_kinds),UPDATE(event_kinds) ON TABLE public.webhooks TO taskpro_app;


--
-- Name: COLUMN webhooks.enabled; Type: ACL; Schema: public; Owner: taskpro_owner
--

GRANT SELECT(enabled),UPDATE(enabled) ON TABLE public.webhooks TO taskpro_app;


--
-- Name: COLUMN webhooks.failing_since; Type: ACL; Schema: public; Owner: taskpro_owner
--

GRANT SELECT(failing_since),UPDATE(failing_since) ON TABLE public.webhooks TO taskpro_app;


--
-- Name: COLUMN webhooks.created_by; Type: ACL; Schema: public; Owner: taskpro_owner
--

GRANT SELECT(created_by) ON TABLE public.webhooks TO taskpro_app;


--
-- Name: COLUMN webhooks.created_at; Type: ACL; Schema: public; Owner: taskpro_owner
--

GRANT SELECT(created_at) ON TABLE public.webhooks TO taskpro_app;


--
-- Name: COLUMN webhooks.updated_at; Type: ACL; Schema: public; Owner: taskpro_owner
--

GRANT SELECT(updated_at),UPDATE(updated_at) ON TABLE public.webhooks TO taskpro_app;


--
-- Name: TABLE workspace_counters; Type: ACL; Schema: public; Owner: taskpro_owner
--

GRANT SELECT ON TABLE public.workspace_counters TO taskpro_app;
GRANT SELECT,UPDATE ON TABLE public.workspace_counters TO taskpro_auth;
GRANT SELECT,INSERT,DELETE,UPDATE ON TABLE public.workspace_counters TO taskpro_worker;


--
-- Name: TABLE workspaces; Type: ACL; Schema: public; Owner: taskpro_owner
--

GRANT SELECT ON TABLE public.workspaces TO taskpro_app;
GRANT SELECT ON TABLE public.workspaces TO taskpro_auth;
GRANT SELECT,INSERT,DELETE,UPDATE ON TABLE public.workspaces TO taskpro_worker;


--
-- Name: COLUMN workspaces.name; Type: ACL; Schema: public; Owner: taskpro_owner
--

GRANT UPDATE(name) ON TABLE public.workspaces TO taskpro_app;


--
-- Name: COLUMN workspaces.slug; Type: ACL; Schema: public; Owner: taskpro_owner
--

GRANT UPDATE(slug) ON TABLE public.workspaces TO taskpro_app;


--
-- Name: COLUMN workspaces.members_create_projects; Type: ACL; Schema: public; Owner: taskpro_owner
--

GRANT UPDATE(members_create_projects) ON TABLE public.workspaces TO taskpro_app;


--
-- Name: COLUMN workspaces.members_create_tokens; Type: ACL; Schema: public; Owner: taskpro_owner
--

GRANT UPDATE(members_create_tokens) ON TABLE public.workspaces TO taskpro_app;


--
-- Name: COLUMN workspaces.updated_at; Type: ACL; Schema: public; Owner: taskpro_owner
--

GRANT UPDATE(updated_at) ON TABLE public.workspaces TO taskpro_app;


--
-- Name: COLUMN workspaces.deleted_at; Type: ACL; Schema: public; Owner: taskpro_owner
--

GRANT UPDATE(deleted_at) ON TABLE public.workspaces TO taskpro_app;
GRANT UPDATE(deleted_at) ON TABLE public.workspaces TO taskpro_auth;


--
-- Name: TABLE river_job; Type: ACL; Schema: river; Owner: taskpro_owner
--

GRANT SELECT ON TABLE river.river_job TO taskpro_app;
GRANT SELECT ON TABLE river.river_job TO taskpro_auth;
GRANT SELECT,INSERT,DELETE,MAINTAIN,UPDATE ON TABLE river.river_job TO taskpro_worker;


--
-- Name: COLUMN river_job.id; Type: ACL; Schema: river; Owner: taskpro_owner
--

GRANT INSERT(id) ON TABLE river.river_job TO taskpro_app;
GRANT INSERT(id) ON TABLE river.river_job TO taskpro_auth;


--
-- Name: COLUMN river_job.state; Type: ACL; Schema: river; Owner: taskpro_owner
--

GRANT INSERT(state) ON TABLE river.river_job TO taskpro_app;
GRANT INSERT(state) ON TABLE river.river_job TO taskpro_auth;


--
-- Name: COLUMN river_job.max_attempts; Type: ACL; Schema: river; Owner: taskpro_owner
--

GRANT INSERT(max_attempts) ON TABLE river.river_job TO taskpro_app;
GRANT INSERT(max_attempts) ON TABLE river.river_job TO taskpro_auth;


--
-- Name: COLUMN river_job.created_at; Type: ACL; Schema: river; Owner: taskpro_owner
--

GRANT INSERT(created_at) ON TABLE river.river_job TO taskpro_app;
GRANT INSERT(created_at) ON TABLE river.river_job TO taskpro_auth;


--
-- Name: COLUMN river_job.scheduled_at; Type: ACL; Schema: river; Owner: taskpro_owner
--

GRANT INSERT(scheduled_at) ON TABLE river.river_job TO taskpro_app;
GRANT INSERT(scheduled_at) ON TABLE river.river_job TO taskpro_auth;


--
-- Name: COLUMN river_job.priority; Type: ACL; Schema: river; Owner: taskpro_owner
--

GRANT INSERT(priority) ON TABLE river.river_job TO taskpro_app;
GRANT INSERT(priority) ON TABLE river.river_job TO taskpro_auth;


--
-- Name: COLUMN river_job.args; Type: ACL; Schema: river; Owner: taskpro_owner
--

GRANT INSERT(args) ON TABLE river.river_job TO taskpro_app;
GRANT INSERT(args) ON TABLE river.river_job TO taskpro_auth;


--
-- Name: COLUMN river_job.kind; Type: ACL; Schema: river; Owner: taskpro_owner
--

GRANT INSERT(kind),UPDATE(kind) ON TABLE river.river_job TO taskpro_app;
GRANT INSERT(kind),UPDATE(kind) ON TABLE river.river_job TO taskpro_auth;


--
-- Name: COLUMN river_job.metadata; Type: ACL; Schema: river; Owner: taskpro_owner
--

GRANT INSERT(metadata) ON TABLE river.river_job TO taskpro_app;
GRANT INSERT(metadata) ON TABLE river.river_job TO taskpro_auth;


--
-- Name: COLUMN river_job.queue; Type: ACL; Schema: river; Owner: taskpro_owner
--

GRANT INSERT(queue) ON TABLE river.river_job TO taskpro_app;
GRANT INSERT(queue) ON TABLE river.river_job TO taskpro_auth;


--
-- Name: COLUMN river_job.tags; Type: ACL; Schema: river; Owner: taskpro_owner
--

GRANT INSERT(tags) ON TABLE river.river_job TO taskpro_app;
GRANT INSERT(tags) ON TABLE river.river_job TO taskpro_auth;


--
-- Name: COLUMN river_job.unique_key; Type: ACL; Schema: river; Owner: taskpro_owner
--

GRANT INSERT(unique_key) ON TABLE river.river_job TO taskpro_app;
GRANT INSERT(unique_key) ON TABLE river.river_job TO taskpro_auth;


--
-- Name: COLUMN river_job.unique_states; Type: ACL; Schema: river; Owner: taskpro_owner
--

GRANT INSERT(unique_states) ON TABLE river.river_job TO taskpro_app;
GRANT INSERT(unique_states) ON TABLE river.river_job TO taskpro_auth;


--
-- Name: SEQUENCE river_job_id_seq; Type: ACL; Schema: river; Owner: taskpro_owner
--

GRANT USAGE ON SEQUENCE river.river_job_id_seq TO taskpro_app;
GRANT USAGE ON SEQUENCE river.river_job_id_seq TO taskpro_auth;
GRANT USAGE ON SEQUENCE river.river_job_id_seq TO taskpro_worker;


--
-- Name: TABLE river_leader; Type: ACL; Schema: river; Owner: taskpro_owner
--

GRANT SELECT,INSERT,DELETE,UPDATE ON TABLE river.river_leader TO taskpro_worker;


--
-- Name: TABLE river_queue; Type: ACL; Schema: river; Owner: taskpro_owner
--

GRANT SELECT,INSERT,DELETE,UPDATE ON TABLE river.river_queue TO taskpro_worker;


--
-- PostgreSQL database dump complete
--

\unrestrict schema

