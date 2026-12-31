-- +goose Up
-- +goose StatementBegin

-- The same roles as before. With a setting of its own PostgreSQL called this function for every project, in every rule of
-- every table. Without one it becomes a part of the query. "return" binds the names now, so that no search_path matters.
create or replace function app.fixed_role(role text) returns text[] language sql immutable
  return case role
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
    else '{}'::text[] end;

-- +goose StatementEnd
