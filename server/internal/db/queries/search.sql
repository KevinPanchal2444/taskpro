-- The tasks that contain the words, the best first. Hits in a comment name it, the others say 0. The words are written as
-- to_tsquery wants them.
-- name: SearchTasks :many
select task_id::uuid as task_id, coalesce(comment_id::uuid, '00000000-0000-0000-0000-000000000000')::uuid as comment_id, only_newest::boolean as only_newest
from app.search_tasks(to_tsquery('simple', @words::text), 50, sqlc.narg(project)::uuid, sqlc.narg(category)::text, sqlc.narg(assignee)::uuid) f;

-- name: TasksWithNumber :many
select id from tasks where number = @number and deleted_at is null order by id desc;

-- Those of these tasks that the filters of a search leave, in the same order.
-- name: FilterTasks :many
select t.id from tasks t
where t.id = any(@ids::uuid[]) and t.deleted_at is null
  and (sqlc.narg(project)::uuid is null or t.project_id = sqlc.narg(project))
  and (sqlc.narg(category)::text is null or t.status_id in (select s.id from statuses s where s.category = sqlc.narg(category)))
  and (sqlc.narg(assignee)::uuid is null or t.assignee_id = sqlc.narg(assignee))
order by array_position(@ids::uuid[], t.id);

-- The title and a passage of about 30 words, with the found words between the characters 1 and 2. The passage comes from the
-- comment, if one of the task is named, otherwise from the description. If the words do not stand together in it, each one
-- counts alone. ts_headline leaves out what looks like HTML, so < travels as the character 3. Mentions lose their id. Texts
-- that the person cannot see are missing. ts_headline is slow, so of a long text it gets 3,000 characters around the place
-- where the words stand together, or else around the first word. Regular expressions find it, but not with regexp_instr,
-- which looks at the whole text every time.
-- name: Passages :many
with texts as materialized (
  select t.id, t.title, regexp_replace(coalesce(c.body, t.description), '\[@\]\(user:[0-9a-f-]+\)', '@', 'g')::text as body
  from tasks t left join comments c on c.task_id = t.id and c.id = any(@comments::uuid[])
  where t.id = any(@tasks::uuid[])
), places as materialized (
  select id, title, body, case when length(body) > 3000 then greatest(strpos(body, coalesce(substring(body from @together::text), substring(body from @found::text), '')) - 300, 1) else 1 end as begins from texts
), pieces as materialized (
  select id, title, translate(
    case when begins = 1 then left(body, 3000) else regexp_replace(substr(body, begins, 3000), '^\S{0,200}\s', '') end,
    e'<\x01\x02\x03', e'\x03   ')::text as piece from places
)
select id,
  ts_headline('simple', translate(title, e'<\x01\x02\x03', e'\x03   '), to_tsquery('simple', @any_word::text), e'HighlightAll=true, StartSel=\x01, StopSel=\x02')::text as title,
  ts_headline('simple', piece,
    to_tsquery('simple', case when to_tsvector('simple', piece) @@ to_tsquery('simple', @words::text) then @words::text else @any_word::text end),
    e'MaxFragments=1, MaxWords=30, MinWords=15, ShortWord=0, StartSel=\x01, StopSel=\x02')::text as passage
from pieces;
