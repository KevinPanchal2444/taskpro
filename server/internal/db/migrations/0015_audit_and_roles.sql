-- +goose Up
-- +goose StatementBegin

-- Requests cannot read the internet addresses of events. This is the one of an entry in the audit log, for those who may
-- read it, and empty if there is none any more.
create function app.audit_address(entry bigint) returns text
  language sql stable security definer set search_path = ''
  as $$
    select coalesce((select host(e.ip) from public.events e
      where (select app.can('audit.read')) and e.workspace_id = (select app.workspace_id()) and e.seq = entry and e.is_audit), '')
  $$;

-- What an event holds, without the name of its project and the keys of its tasks for somebody who cannot know them. Whoever
-- may join private projects knows their names. An own role can read the audit log without that.
create function app.data_to_show(project uuid, data jsonb) returns jsonb
  language sql stable set search_path = ''
  as $$
    select case when project is null or data #> '{changes,name}' is null and not data ? 'key' then data
                when exists (select 1 from public.projects p where p.id = project) or app.can('projects.join') then data
                else (data #- '{changes,name}') - 'key' end
  $$;

-- Whoever leaves the workspace gives their own role back. Otherwise it could never be deleted.
create function app.give_role_back() returns trigger
  language plpgsql set search_path = ''
  as $$ begin new.role_id := null; return new; end $$;
create trigger member_gives_role_back before update on workspace_members
  for each row when (new.removed_at is not null and new.role_id is not null) execute function app.give_role_back();

-- Whether the person could change own roles of this kind at all. Who has such a role is a secret otherwise, because one
-- for projects may be in use in private ones.
create function app.may_change_roles(kind text) returns boolean
  language sql stable set search_path = ''
  as $$ select app.can('roles.manage') and (kind = 'workspace' or app.can('projects.manage_open') and app.can('projects.join')) $$;

-- Whether a role for projects may allow this from now on. Somebody who has the role in a project gets nothing there that they
-- did not have: they can join a private project, and then it hears of that.
create function app.may_grow(wanted uuid, allows text[]) returns boolean
  language sql stable security definer set search_path = ''
  as $$
    select not exists (select 1 from public.project_members pm left join app.project_access() a on a.project_id = pm.project_id
      where pm.workspace_id = (select app.workspace_id()) and pm.user_id = (select app.user_id()) and pm.role_id = wanted
        and not coalesce(allows <@ a.permissions, false))
  $$;
create function app.guard_role() returns trigger
  language plpgsql set search_path = ''
  as $$
  begin
    if current_user = 'taskpro_app' then
      if not app.may_grow(new.id, new.permissions) then
        raise exception 'this role would give the person more than they have in a project' using errcode = '42501', constraint = 'role_held';
      end if;
    end if;
    return new;
  end $$;
create trigger guard_role before update on roles for each row
  when (new.scope = 'project' and new.permissions is distinct from old.permissions) execute function app.guard_role();

-- As in 0001, and in the branch project.members also: nobody takes from everybody what they do not have themselves.
-- Administrators are managers where a project is open, so opening gives them that and closing takes it. Until there were own
-- roles, whoever had project.members had everything else too.
create or replace function app.guard_change() returns trigger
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

-- How many people have each own role, and in how many projects.
create function app.role_use() returns table (role_id uuid, people bigint, projects bigint)
  language sql stable security definer set search_path = ''
  as $$
    select m.role_id, count(*), 0::bigint from public.workspace_members m
    where (select app.may_change_roles('workspace')) and m.workspace_id = (select app.workspace_id()) and m.role_id is not null group by m.role_id
    union all
    select pm.role_id, count(distinct pm.user_id), count(distinct pm.project_id) from public.project_members pm
    where (select app.may_change_roles('project')) and pm.workspace_id = (select app.workspace_id()) and pm.role_id is not null group by pm.role_id
  $$;

-- Who has an own role, and where. In a project that is not reachable the person manages no people. An archived one is.
create function app.role_holders(wanted uuid) returns table (user_id uuid, project_id uuid, reachable boolean)
  language sql stable security definer set search_path = ''
  as $$
    select m.user_id, null::uuid, true from public.workspace_members m
    where (select app.may_change_roles('workspace')) and m.workspace_id = (select app.workspace_id()) and m.role_id = wanted
    union all
    select pm.user_id, pm.project_id, coalesce('project.members' = any (a.permissions) and (not a.deleted or 'project.delete' = any (a.permissions)), false)
    from public.project_members pm left join app.project_access() a on a.project_id = pm.project_id
    where (select app.may_change_roles('project')) and pm.workspace_id = (select app.workspace_id()) and pm.role_id = wanted
  $$;

-- The invitations that end when this role loses a permission or is replaced, for the events about it. See role_after_change.
create function app.invitations_by_role(wanted uuid) returns uuid[]
  language sql stable security definer set search_path = ''
  as $$
    select coalesce(array_agg(i.id order by i.id), '{}') from public.invitations i
    where (select app.may_change_roles(r.scope) from public.roles r where r.id = wanted and r.workspace_id = (select app.workspace_id()))
      and i.workspace_id = (select app.workspace_id()) and i.accepted_at is null and i.cancelled_at is null
      and (exists (select 1 from public.workspace_members m where m.workspace_id = i.workspace_id and m.user_id = i.invited_by and m.role_id = wanted)
           or exists (select 1 from public.project_members pm where pm.project_id = i.project_id and pm.user_id = i.invited_by and pm.role_id = wanted))
  $$;

-- Gives everybody who has an own role in a project another role there, also in archived and deleted projects, which would
-- hold the role for ever otherwise. The rest is as in may_give_in: nobody gives more than they have there, and nobody
-- changes somebody who has more.
create function app.replace_project_role(old_role uuid, new_role text, new_role_id uuid) returns bigint
  language plpgsql security definer set search_path = ''
  as $$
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

revoke execute on function app.audit_address(bigint), app.data_to_show(uuid, jsonb), app.may_grow(uuid, text[]), app.guard_role(), app.give_role_back(), app.may_change_roles(text), app.role_use(), app.role_holders(uuid),
  app.invitations_by_role(uuid), app.replace_project_role(uuid, text, uuid) from public;
grant execute on function app.audit_address(bigint), app.data_to_show(uuid, jsonb), app.may_grow(uuid, text[]), app.may_change_roles(text), app.role_use(), app.role_holders(uuid),
  app.invitations_by_role(uuid), app.replace_project_role(uuid, text, uuid) to taskpro_app;

-- +goose StatementEnd
