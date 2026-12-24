-- The database alone decides who may do what. These ask it: 'allowed', 'visible' (but not allowed) or 'hidden'.

-- name: AskWorkspace :one
select case when app.can(@permission) then 'allowed'
            when app.workspace_id() is not null then 'visible'
            else 'hidden' end::text;

-- An archived project can only be read, exported and deleted. Whoever may delete one may also restore it.
-- name: AskProject :one
select case when @project::uuid = any (app.projects_with(@permission, @permission in ('project.read', 'project.export', 'project.delete')))
              or @permission = 'project.delete' and @project = any (app.deleted_projects()) then 'allowed'
            when exists (select 1 from projects where id = @project) then 'visible'
            else 'hidden' end::text;
