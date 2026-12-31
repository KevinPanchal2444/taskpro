import { afterAll, beforeAll, expect, test } from 'vitest'
import { count, longPlace, longWord, looking, type Looking } from './look'

let server: Looking
beforeAll(async () => {
  server = await looking()
  await server.setUp((await server.open()).page)
}, 60_000)
afterAll(() => server?.stop())

test('the inbox with every kind of news, and who watches a task', { timeout: 240_000 }, async () => {
  const { page, faults } = await server.signIn('ann@example.com', '/w/blue-door')
  await server.lookAt(page, '/w/blue-door/inbox', 'an empty inbox')

  for (const n of [1, 2, 3]) await server.join(`${n} ${longWord}`, `${n}@example.com`, { 'blue-door': 'member' })
  await server.ask(count(`insert into projects (workspace_id, key, name, visibility, created_by) select w.id, 'LONGPLACE1', '${longPlace}', 'workspace', u.id from workspaces w, auth.users u where u.is_instance_admin`))
  await server.ask(count(`insert into statuses (workspace_id, project_id, name, category, color, position) select workspace_id, id, '${longWord.slice(0, 40)}', 'todo', 'blue', 1 from projects`))
  await server.ask(
    count(`insert into tasks (workspace_id, project_id, number, type_id, status_id, title, due_date, rank, created_by) select p.workspace_id, p.id, n, (select id from task_types where is_default), (select id from statuses), n || ' ${longWord}', '2020-01-01', 'm' || n, p.created_by from projects p, generate_series(1, 8) n`),
  )
  await server.ask(count(`insert into task_watchers (workspace_id, project_id, task_id, user_id) select t.workspace_id, t.project_id, t.id, u.id from tasks t, auth.users u where t.number = 1`))
  // Three of each kind: of now and unread, of yesterday, and of last month. The first two kinds are about the same task.
  const kinds = `(values (1, 'assigned'), (1, 'mentioned'), (2, 'commented'), (3, 'status_changed'), (4, 'due_soon'), (5, 'overdue'), (null, 'added_to_project'), (null, 'assigned')) k (number, kind)`
  await server.ask(
    count(`insert into notifications (id, workspace_id, user_id, kind, actor_id, project_id, task_id, tasks, dedupe_key, created_at, read_at) select uuidv7(-a.age), p.workspace_id, p.created_by, k.kind, case when k.kind !~ 'due' then (select id from auth.users where email = '1@example.com') end, p.id, t.id, case when k.number is null and k.kind = 'assigned' then 12 else 1 end, k.kind || coalesce(k.number, 0) || a.age, now() - a.age, case when a.age > '0' then now() end from projects p cross join ${kinds} cross join (values (interval '0'), (interval '1 day'), (interval '40 days')) a (age) left join tasks t on t.number = k.number`),
  )
  await server.lookAt(page, '/w/blue-door/inbox', 'an inbox with everything')
  expect(await page.locator('[data-told]').count()).toBe(8)
  await page.getByText('assigned 12 tasks to you').waitFor()
  await server.lookAt(page, '/w/blue-door/inbox?show=all&task=LONGPLACE1-1', 'all of the inbox beside a task')
  expect(await page.locator('[data-told]').count()).toBe(24)

  await server.lookAt(page, '/w/blue-door/t/LONGPLACE1-1', 'a watched task')
  await expect.poll(() => page.locator('[data-watchers]').getAttribute('data-watchers')).toBe('4')
  expect(faults).toEqual([])
  server.nothingWrong(3)
})
