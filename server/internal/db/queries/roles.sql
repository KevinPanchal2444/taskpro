-- Everybody in the workspace may read what the own roles allow. Changeable is what the rule app_use says.
-- name: Roles :many
select r.id, r.scope, r.name, r.permissions,
  (app.may_change_roles(r.scope) and (r.scope = 'project' or r.permissions <@ (select app.my_permissions())))::bool as changeable,
  coalesce(u.people, 0)::bigint as people, coalesce(u.projects, 0)::bigint as projects
from roles r left join app.role_use() u on u.role_id = r.id
where r.workspace_id = app.workspace_id() order by r.scope desc, lower(r.name), r.id;

-- name: RoleToChange :one
select scope, name, permissions from roles where workspace_id = app.workspace_id() and id = @id;

-- name: RoleToGive :one
select name from roles where workspace_id = app.workspace_id() and id = @id and scope = @scope;

-- name: AddRole :one
insert into roles (workspace_id, scope, name, permissions) values (app.workspace_id(), @scope, @name, @permissions) returning id;

-- name: ChangeRoleItself :execrows
update roles set name = @name, permissions = @permissions, updated_at = now() where workspace_id = app.workspace_id() and id = @id;

-- name: DeleteRole :execrows
delete from roles where workspace_id = app.workspace_id() and id = @id;

-- name: RoleHolders :many
select user_id::uuid as person, coalesce(project_id, '00000000-0000-0000-0000-000000000000')::uuid as project, reachable::bool as reachable from app.role_holders(@role) h;

-- name: InvitationsByRole :one
select app.invitations_by_role(@role)::uuid[];

-- name: ReplaceMemberRole :execrows
update workspace_members set role = @role, role_id = sqlc.narg(becomes) where workspace_id = app.workspace_id() and role_id = @was and removed_at is null;

-- name: ReplaceProjectRole :one
select app.replace_project_role(@was, @role, sqlc.narg(becomes))::bigint;

-- name: AccessOfMember :one
select m.role, m.role_id, r.name as role_name, r.permissions as role_permissions, w.members_create_projects
from workspace_members m join workspaces w on w.id = m.workspace_id left join roles r on r.workspace_id = m.workspace_id and r.id = m.role_id and r.scope = 'workspace'
where m.workspace_id = app.workspace_id() and m.user_id = @person and m.removed_at is null;

-- The projects that both can see: the rules leave out what the person who asks cannot.
-- name: AccessInProjects :many
select p.id, p.key, p.name, p.visibility, p.default_role, p.archived_at, m.role, m.role_id, r.name as role_name, r.permissions as role_permissions
from projects p left join project_members m on m.project_id = p.id and m.user_id = @person
left join roles r on r.workspace_id = m.workspace_id and r.id = m.role_id and r.scope = 'project'
where p.deleted_at is null and p.id > @after and (m.user_id is not null or p.visibility = 'workspace' and not @is_guest::bool)
order by p.id limit @most;
