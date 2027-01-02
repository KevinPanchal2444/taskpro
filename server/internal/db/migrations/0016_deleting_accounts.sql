-- +goose Up
-- +goose StatementBegin

-- As in 0001, with two differences. A deleted workspace needs no owner: whoever has deleted their only one can delete their
-- account. And the weaker lock lets others go on who write rows of the workspace, which would otherwise wait in a circle.
create or replace function app.member_after_change() returns trigger
  language plpgsql security definer set search_path = ''
  as $$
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

-- As in 0001, except that it locks the person. Otherwise somebody whose account is being deleted could make a workspace that
-- belongs to nobody.
create or replace function app.create_workspace(new_name text, new_slug text, type_names text[]) returns uuid
  language plpgsql security definer set search_path = ''
  as $$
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

-- Everything about a person that does not belong to the work of others. The row itself stays, because tasks, comments and
-- entries of the logs name its id. Whatever later stores more about a person has to be added here; a test looks for the
-- name and the address in all tables.
create function app.forget_person(person uuid, at timestamptz) returns void
  language plpgsql security definer set search_path = ''
  as $$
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
revoke execute on function app.forget_person(uuid, timestamptz) from public;
grant execute on function app.forget_person(uuid, timestamptz) to taskpro_auth;

-- +goose StatementEnd
