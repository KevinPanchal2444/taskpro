-- For a transaction whose person or workspace did not exist when it began.
-- name: ActAs :exec
select set_config('app.user_id', (sqlc.arg(user_id)::uuid)::text, true), set_config('app.workspace_id', (sqlc.arg(workspace_id)::uuid)::text, true);

-- Leaving writes its event before the rows and other changes after them, so without this lock two of them could wait for
-- each other. It is also why nobody can lose a right between the question for it and the change.
-- name: LockWorkspace :exec
select pg_advisory_xact_lock(hashtextextended(app.workspace_id()::text, 0));

-- name: MayCreateWorkspace :one
select app.may_create_workspace()::boolean;

-- name: CreateWorkspace :one
select app.create_workspace(@name, @slug, array['Task', 'Bug'])::uuid;

-- name: ShowWorkspace :one
select w.id, w.name, w.slug, w.members_create_projects, w.members_create_tokens, m.role, app.my_permissions()::text[] as permissions, c.last_seq
from workspaces w
join workspace_members m on m.workspace_id = w.id and m.user_id = app.user_id()
join workspace_counters c on c.workspace_id = w.id
where w.id = app.workspace_id();

-- name: ChangeWorkspace :execrows
update workspaces set name = coalesce(sqlc.narg(name), name),
  members_create_projects = coalesce(sqlc.narg(members_create_projects), members_create_projects),
  members_create_tokens = coalesce(sqlc.narg(members_create_tokens), members_create_tokens), updated_at = now()
where id = app.workspace_id();

-- Apart from the others, because PostgreSQL locks a row more strongly when a statement names a column with a unique index:
-- every event of the workspace would wait, and whoever holds its counter already would block this change and be blocked by it.
-- name: ChangeSlug :execrows
update workspaces set slug = @slug, updated_at = now() where id = app.workspace_id();

-- name: DeleteWorkspace :execrows
update workspaces set deleted_at = now() where id = app.workspace_id();

-- name: NewestNumber :one
select last_seq from workspace_counters where workspace_id = app.workspace_id();

-- The view shows guests only the people of their projects, and addresses only to those who may see them. Whoever has left
-- is in it too, without an address, because old tasks still name them.
-- name: PeopleAfter :many
select id, name, avatar_key, coalesce(email, '') as email, (removed_at is null and deactivated_at is null)::bool as active from people
where id > @after order by id limit @most;

-- name: AvatarOf :one
select avatar_key::text from people where id = @id and avatar_key is not null;

-- name: MembersAfter :many
select p.id, p.name, p.avatar_key, p.email, m.role, m.role_id, r.name as role_name, m.joined_at from people p
join workspace_members m on m.workspace_id = app.workspace_id() and m.user_id = p.id and m.removed_at is null
left join roles r on r.workspace_id = m.workspace_id and r.id = m.role_id
where p.id > @after order by p.id limit @most;

-- name: RoleOfMember :one
select m.role, m.role_id, r.name as role_name from workspace_members m left join roles r on r.workspace_id = m.workspace_id and r.id = m.role_id
where m.workspace_id = app.workspace_id() and m.user_id = @user_id and m.removed_at is null;

-- name: OpenInvitationsBy :one
select app.open_invitations(@person)::uuid[];

-- name: ChangeRole :execrows
update workspace_members set role = @role, role_id = sqlc.narg(role_id) where workspace_id = app.workspace_id() and user_id = @user_id and removed_at is null;

-- name: RemoveMember :execrows
update workspace_members set removed_at = now() where workspace_id = app.workspace_id() and user_id = @user_id and removed_at is null;

-- name: LeaveWorkspace :exec
select app.leave_workspace();
