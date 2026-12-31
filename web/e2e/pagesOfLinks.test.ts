import { afterAll, beforeAll, expect, test } from 'vitest'
import { button, count, longPlace, longWord, looking, type Looking } from './look'

let server: Looking
beforeAll(async () => {
  server = await looking()
  await server.setUp((await server.open()).page)
}, 60_000)
afterAll(() => server?.stop())

test('types of tasks and links between tasks', { timeout: 150_000 }, async () => {
  const { page, faults } = await server.signIn('ann@example.com', '/w/blue-door')
  await server.ask(count(`insert into task_types (workspace_id, name, icon, color, position, archived_at) select w.id, case n when 1 then '${longWord.slice(0, 40)}' else 'Type ' || n end, (array['bug', 'flask', 'truck'])[n], (array['red', 'violet', 'amber'])[n], n + 1, case n when 3 then now() end from workspaces w, generate_series(1, 3) n`))
  await server.lookAt(page, '/w/blue-door/settings/types', 'types of tasks')
  await button(page, 'Add type').click()
  await page.getByRole('dialog').getByRole('button', { name: 'Add type' }).click()
  await page.getByText('Give the type a name').waitFor()
  await server.look(page, 'a new type with a fault')

  await server.ask(count(`insert into projects (workspace_id, key, name, visibility, created_by) select w.id, 'LONGPLACE1', '${longPlace}', 'workspace', u.id from workspaces w, auth.users u`))
  await server.ask(count(`insert into statuses (workspace_id, project_id, name, category, color, position) select workspace_id, id, 'To do', 'todo', 'blue', 1 from projects`))
  await server.ask(count(`insert into tasks (workspace_id, project_id, number, type_id, status_id, title, priority, due_date, rank, created_by, assignee_id) select p.workspace_id, p.id, n, (select id from task_types where name = '${longWord.slice(0, 40)}'), (select id from statuses), n || ' ${longWord}', 4, '2020-01-01', 'm' || n, p.created_by, p.created_by from projects p, generate_series(1, 6) n`))
  await server.ask(count(`insert into task_links (workspace_id, from_project_id, from_task_id, to_project_id, to_task_id, kind, created_by) select a.workspace_id, a.project_id, a.id, b.project_id, b.id, case when a.number + b.number in (3, 4) then 'blocks' when a.number + b.number = 5 then 'relates' else 'duplicates' end, a.created_by from tasks a, tasks b where (a.number, b.number) in ((2, 1), (1, 3), (1, 4), (1, 5), (6, 1))`))
  await page.goto('/w/blue-door/t/LONGPLACE1-1')
  await expect.poll(() => page.locator('[data-link]').count()).toBe(5)
  await server.look(page, 'a task with links')
  await button(page, 'Link a task').click()
  await page.getByLabel('The other task').fill(longWord.slice(0, 20))
  await page.locator('[data-hit]').first().waitFor()
  await server.look(page, 'the choice of a task to link')
  await server.lookAt(page, '/w/blue-door/p/LONGPLACE1', 'a board with a blocked task')
  await server.lookAt(page, '/w/blue-door/p/LONGPLACE1?layout=list', 'a list with a blocked task')
  await button(page, 'Choose tasks').click()
  for (const n of [1, 2, 3]) await page.getByRole('checkbox', { name: new RegExp(`^LONGPLACE1-${n} `) }).check()
  await page.getByText('3 tasks chosen').waitFor()
  await server.look(page, 'a list with chosen tasks')
  await server.lookAt(page, '/w/blue-door', 'my work with a blocked task')
  expect(faults).toEqual([])
  server.nothingWrong(6)
})
