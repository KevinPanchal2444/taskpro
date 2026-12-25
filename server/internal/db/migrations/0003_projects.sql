-- +goose Up
-- +goose StatementBegin

-- app.open_invitations for one project: the invitations that end when this person leaves it or gets a lower role there.
create function app.open_invitations_in(project uuid, person uuid) returns uuid[]
  language sql stable security definer set search_path = ''
  as $$
    select coalesce(array_agg(i.id order by i.id), '{}') from public.invitations i
    where i.workspace_id = (select app.workspace_id()) and i.project_id = project and i.invited_by = person
      and i.accepted_at is null and i.cancelled_at is null
      and (person = (select app.user_id()) or project = any ((select app.projects_with('project.members'))::uuid[]))
  $$;
revoke execute on function app.open_invitations_in(uuid, uuid) from public;
grant execute on function app.open_invitations_in(uuid, uuid) to taskpro_app, taskpro_worker;

-- Whoever accepts an invitation into a project: the server asks once more, in the name of the sender.
grant execute on function app.may_give_in(uuid, text, uuid) to taskpro_auth;

-- +goose StatementEnd
