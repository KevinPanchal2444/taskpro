-- The rules show a deleted project only to those who may restore it.
-- name: ProjectsAfter :many
select p.id, p.key, p.name, p.visibility, p.default_role, p.archived_at, p.deleted_at, a.permissions::text[] as permissions
from projects p join app.project_access() a on a.project_id = p.id
where p.id > @after and case @state::text when 'deleted' then p.deleted_at is not null
                                          when 'archived' then p.deleted_at is null and p.archived_at is not null
                                          else p.deleted_at is null and p.archived_at is null end
order by p.id limit @most;

-- name: PrivateProjectsAfter :many
select id::uuid as id, key::text as key, name::text as name, managers::uuid[] as managers from app.private_projects() p
where id > @after::uuid
  and not exists (select from project_members m where m.project_id = p.id and m.user_id = app.user_id())
order by id limit @most;

-- name: ShowProject :one
select p.id, p.key, p.name, p.description, p.visibility, p.default_role, p.archived_at, p.deleted_at, a.permissions::text[] as permissions
from projects p join app.project_access() a on a.project_id = p.id where p.id = @id;

-- name: StatusesOf :many
select id, name, category, color, position from statuses where project_id = @project order by position, id;

-- name: CreateProject :one
select app.create_project(@key, @name, @visibility, @default_role, @statuses::text[])::uuid;

-- An archived project can be brought back by those who may manage it, although nobody may manage it otherwise.
-- name: MayUnarchive :one
select (@project::uuid = any (app.projects_with('project.manage', true)))::bool;

-- name: ChangeProject :execrows
update projects set name = coalesce(sqlc.narg(name), name), description = coalesce(sqlc.narg(description), description),
  visibility = coalesce(sqlc.narg(visibility), visibility), default_role = coalesce(sqlc.narg(default_role), default_role),
  archived_at = case sqlc.narg(archived)::bool when true then coalesce(archived_at, now()) when false then null else archived_at end, updated_at = now()
where id = @id;

-- name: DeleteProject :execrows
update projects set deleted_at = now(), updated_at = now() where id = @id;

-- name: RestoreProject :execrows
update projects set deleted_at = null, updated_at = now() where id = @id;

-- name: JoinProject :exec
select app.join_project(@id);

-- name: IsMember :one
select app.is_member(@person);

-- Those with a role of their own, and those whom an open project lets in. The view shows guests only people they may know.
-- name: ProjectPeopleAfter :many
select pe.id, pe.name, pe.avatar_key, pe.role as in_workspace, coalesce('projects.manage_open' = any (wr.permissions), false)::bool as manages_open,
  pm.role as own_role, pm.role_id, pr.name as role_name, pr.permissions as role_permissions
from projects p cross join people pe left join project_members pm on pm.project_id = p.id and pm.user_id = pe.id
left join roles wr on wr.workspace_id = p.workspace_id and wr.id = pe.role_id left join roles pr on pr.workspace_id = p.workspace_id and pr.id = pm.role_id
where p.id = @project and pe.removed_at is null and pe.id > @after
  and (pm.user_id is not null or p.visibility = 'workspace' and pe.role <> 'guest')
order by pe.id limit @most;

-- name: RoleInProject :one
select m.role, m.role_id, r.name as role_name from project_members m left join roles r on r.workspace_id = m.workspace_id and r.id = m.role_id
where m.project_id = @project and m.user_id = @person;

-- name: PutProjectMember :exec
insert into project_members (workspace_id, project_id, user_id, role, role_id) values (app.workspace_id(), @project, @person, @role, sqlc.narg(role_id))
on conflict (project_id, user_id) do update set role = excluded.role, role_id = excluded.role_id;

-- name: RemoveProjectMember :execrows
delete from project_members where project_id = @project and user_id = @person;

-- name: OpenInvitationsIn :one
select app.open_invitations_in(@project, @person)::uuid[];

-- The person of the transaction must be the one who sent the invitation.
-- name: MayGiveIn :one
select app.may_give_in(@project, @role, null)::bool;
