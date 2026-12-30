import { afterAll, beforeAll, test } from 'vitest'
import { button, count, longPlace, longWord, looking, type Looking } from './look'

let server: Looking
beforeAll(async () => {
  server = await looking()
  await server.setUp((await server.open()).page)
}, 60_000)
afterAll(() => server?.stop())

test('saved views, and what one does with them', { timeout: 120_000 }, async () => {
  const { page } = await server.signIn('ann@example.com', '/w/blue-door/projects')
  await button(page, 'Create project').click()
  await page.getByLabel('Name of the project').fill(longPlace)
  await page.getByLabel('Key', { exact: true }).fill('LONGPLACE1')
  await page.getByLabel('Name of the project').press('Enter')
  await page.waitForURL('**/p/LONGPLACE1')
  await server.ask(
    count(`insert into tasks (workspace_id, project_id, number, type_id, status_id, title, priority, due_date, rank, created_by, assignee_id)
      select p.workspace_id, p.id, n, (select id from task_types t where t.workspace_id = p.workspace_id and is_default), (select id from statuses s where s.project_id = p.id order by position limit 1),
        n || ' ${longWord}', n, '2026-01-05', 'm' || n, p.created_by, p.created_by from projects p, generate_series(1, 4) n`.replace(/\s+/g, ' ')),
  )
  await server.lookAt(page, '/w/blue-door/views/new', 'a new view')
  await button(page, 'Save as view').click()
  await page.getByRole('dialog').waitFor()
  await page.keyboard.press('Enter')
  await page.getByText('Write a name').waitFor()
  await server.look(page, 'saving a view')
  await page.getByLabel('Name', { exact: true }).fill(`${longWord} Norden`)
  await page.getByRole('checkbox', { name: 'Share this view' }).check()
  await page.keyboard.press('Enter')
  await page.waitForURL(url => /views\/[-0-9a-f]{36}/.test(url.pathname))
  await server.look(page, 'a view')

  // One of a project that names somebody who is not there, changed and not saved.
  const filter = [{ field: 'assignee', op: 'in', values: ['me', '00000000-0000-7000-8000-000000000000'] }]
  await page.goto(`/w/blue-door/p/LONGPLACE1?filter=${encodeURIComponent(JSON.stringify(filter))}`)
  await button(page, 'Save as view').click()
  await page.getByRole('dialog').waitFor()
  await page.keyboard.type('Mine')
  await page.keyboard.press('Enter')
  await page.waitForURL(url => /views\/[-0-9a-f]{36}/.test(url.pathname))
  await page.locator('[data-board]').waitFor()
  await page.getByRole('link', { name: 'List' }).click()
  await button(page, 'Discard changes').waitFor()
  await page.getByText('This filter uses something').waitFor()
  await server.look(page, 'a changed view with something that is gone')
  await button(page, 'More for the view Mine').click()
  await page.getByRole('menuitem', { name: 'Delete view' }).click()
  await page.getByRole('dialog').waitFor()
  await server.look(page, 'deleting a view')
  await page.goto('/w/blue-door/projects')
  await page.locator('main li').filter({ hasText: 'Mine' }).getByText(longPlace).waitFor() // the project of a view comes a moment later
  await server.look(page, 'projects and views')
  // Six on one day, one today, and two without a date.
  await server.ask(count(`insert into tasks (workspace_id, project_id, number, type_id, status_id, title, due_date, rank, created_by) select t.workspace_id, t.project_id, 10 + n, t.type_id, t.status_id, n || ' ${longWord}', case when n < 7 then date '2026-01-14' when n = 7 then current_date end, 'n' || n, t.created_by from tasks t, generate_series(1, 9) n where t.number = 1`))
  await server.lookAt(page, '/w/blue-door/p/LONGPLACE1?layout=calendar&day=2026-01-10', 'a month')
  await server.lookAt(page, '/w/blue-door/p/LONGPLACE1?layout=calendar&day=2026-01-14&span=week', 'a week')
  await server.lookAt(page, '/w/blue-door/p/LONGPLACE1?layout=calendar&task=LONGPLACE1-1', 'the present month beside a task')
  server.nothingWrong(8)
})
