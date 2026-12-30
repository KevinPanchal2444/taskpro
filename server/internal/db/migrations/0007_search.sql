-- +goose Up
-- +goose StatementBegin

-- The search, with filters that work on all hits and with the place in which the words stand. As before it runs as the owner,
-- because the rules would stop PostgreSQL from using the index, and applies the same limits itself. Without a filter: null.
-- The score is 2 to 3 if all words stand in the title, 1 to 2 with the description, and up to 1 in a comment, which is
-- named then. Working out how well a text fits is the expensive part, so only the newest 2,000 tasks and 2,000 comments
-- that contain the words are ranked; only_newest says that there were more.
drop function app.search_tasks(tsquery, int, uuid);
create function app.search_tasks(wanted tsquery, max_rows int, only_project uuid, only_category text, only_assignee uuid)
  returns table (task_id uuid, comment_id uuid, score double precision, only_newest boolean)
  language sql stable security definer set search_path = ''
  set plan_cache_mode = force_custom_plan             -- a plan made without knowing the words took 1.6 seconds instead of 26 ms
  as $$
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
revoke execute on function app.search_tasks(tsquery, int, uuid, text, uuid) from public;
grant execute on function app.search_tasks(tsquery, int, uuid, text, uuid) to taskpro_app, taskpro_worker;

-- +goose StatementEnd
