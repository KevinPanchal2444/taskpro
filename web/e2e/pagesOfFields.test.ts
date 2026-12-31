import { afterAll, beforeAll, expect, test } from 'vitest'
import { button, count, longPlace, longWord, looking, type Looking } from './look'

let server: Looking
beforeAll(async () => {
  server = await looking()
  await server.setUp((await server.open()).page)
}, 60_000)
afterAll(() => server?.stop())

const kinds = ['text', 'number', 'date', 'select', 'multi_select', 'checkbox', 'person', 'url']

test('extra fields, where they are made, used and filled', { timeout: 150_000 }, async () => {
  const { page, faults } = await server.signIn('ann@example.com', '/w/blue-door')
  await server.lookAt(page, '/w/blue-door/settings/fields', 'extra fields, none yet')
  await button(page, 'Add field').click()
  const dialog = page.getByRole('dialog')
  await dialog.getByLabel('Name').fill(longWord.slice(0, 40))
  await dialog.getByLabel('Kind').selectOption('select')
  for (const name of [longWord, 'Short']) {
    await dialog.getByRole('button', { name: 'Add option' }).click()
    await dialog.getByLabel(/^Option \d+$/).last().fill(name.slice(0, 60))
  }
  await dialog.getByRole('button', { name: 'Add option' }).click()
  await dialog.getByRole('button', { name: 'Add field' }).click()
  await dialog.getByText('Give every option a name of its own').waitFor()
  await server.look(page, 'a new extra field with a fault')
  await page.keyboard.press('Escape')

  await server.ask(count(`insert into projects (workspace_id, key, name, visibility, created_by) select w.id, 'LONGPLACE1', '${longPlace}', 'workspace', u.id from workspaces w, auth.users u`))
  await server.ask(count(`insert into statuses (workspace_id, project_id, name, category, color, position) select workspace_id, id, 'To do', 'todo', 'blue', 1 from projects`))
  const options = JSON.stringify([
    { id: 'o1', name: longWord.slice(0, 60), color: 'violet' },
    { id: 'o2', name: 'Short', color: 'green' },
  ])
  for (const [at, kind] of kinds.entries()) {
    await server.ask(count(`insert into custom_fields (workspace_id, name, kind, options) select id, '${at % 2 ? kind : `${longWord.slice(0, 50)} ${at}`}', '${kind}', '${kind.includes('select') ? options : '[]'}' from workspaces`))
  }
  await server.ask(count(`insert into custom_fields (workspace_id, name, kind, archived_at) select id, 'Not any more', 'text', now() from workspaces`))
  await server.lookAt(page, '/w/blue-door/p/LONGPLACE1/settings/fields', 'extra fields of a project, none yet')
  await button(page, 'Use a field').click()
  await page.getByRole('menuitem').first().waitFor()
  await page.keyboard.press('Escape')
  await server.ask(count(`insert into project_fields (workspace_id, project_id, field_id, position, required) select p.workspace_id, p.id, f.id, row_number() over (order by f.id), f.kind = 'multi_select' from projects p, custom_fields f where f.archived_at is null`))
  await server.lookAt(page, '/w/blue-door/settings/fields', 'extra fields')
  await server.lookAt(page, '/w/blue-door/p/LONGPLACE1/settings/fields', 'extra fields of a project')

  const values = `case f.kind when 'text' then to_jsonb('${longPlace}'::text) when 'number' then '-1234567.891' when 'date' then '"2030-01-08"' when 'select' then '"o1"' when 'multi_select' then '["o1","o2"]' when 'checkbox' then 'true' when 'person' then to_jsonb(p.created_by) else to_jsonb('https://example.com/${longWord}'::text) end`
  await server.ask(
    count(`insert into tasks (workspace_id, project_id, number, type_id, status_id, title, rank, created_by, custom) select p.workspace_id, p.id, n, (select id from task_types where is_default), (select id from statuses), 'Task ' || n, 'm' || n, p.created_by, case n when 1 then (select jsonb_object_agg(f.id, ${values}) from custom_fields f where archived_at is null) else '{}' end from projects p, generate_series(1, 2) n`),
  )
  await page.goto('/w/blue-door/t/LONGPLACE1-1')
  await page.getByRole('button', { name: 'All 8 fields' }).click()
  await page.locator('[data-task] dl a').waitFor()
  await server.look(page, 'a task with extra fields')
  await server.lookAt(page, '/w/blue-door/t/LONGPLACE1-2', 'a task with empty extra fields')
  const names = (await server.ask(`select string_agg('custom:' || id, ',' order by id) from custom_fields where archived_at is null`)).trim().split(',')
  // As many as fit into a window of 1280 px. With more of them the list scrolls sideways.
  for (const at of [0, 3, 6]) await server.lookAt(page, `/w/blue-door/p/LONGPLACE1?layout=list&columns=key,title,${names.slice(at, at + 3).join(',')}`, `a list with extra fields from ${at + 1}`)
  await button(page, 'New task').click()
  await dialog.getByLabel('Title').fill('Paint')
  await dialog.getByRole('button', { name: 'Create task' }).click()
  await dialog.getByText('This project also needs').waitFor()
  await server.look(page, 'a new task without a needed value')
  expect(faults).toEqual([])
  server.nothingWrong(10)
})
