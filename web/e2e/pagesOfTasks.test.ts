import { readFileSync } from 'node:fs'
import { afterAll, beforeAll, expect, test } from 'vitest'
import { button, count, longPlace, longWord, patient, looking, type Looking } from './look'

let server: Looking
beforeAll(async () => {
  server = await looking()
  await server.setUp((await server.open()).page)
}, 60_000)
afterAll(() => server?.stop())

test('a board, a list, a task and what one does with it, My work and the bin', { timeout: 120_000 }, async () => {
  const { page } = await server.signIn('ann@example.com', '/w/blue-door/projects')
  await button(page, 'Create project').click()
  await page.getByLabel('Name of the project').fill(longPlace)
  await page.getByLabel('Key', { exact: true }).fill('LONGPLACE1')
  await page.getByLabel('Name of the project').press('Enter')
  await page.waitForURL('**/p/LONGPLACE1')
  await page.setViewportSize({ width: 1280, height: 720 })
  await button(page, 'New task in To do').click()
  for (const title of [`${longWord} ${longPlace} `.repeat(3).trim(), 'Short']) {
    await page.keyboard.type(title)
    await page.keyboard.press('Enter')
  }
  await page.locator('[data-card]').nth(1).waitFor()
  await server.look(page, 'a line for new tasks')
  await page.keyboard.press('Escape')
  // Everything that a card can show at once.
  await server.ask(count(`insert into labels (workspace_id, name, color) select id, n || ' ${longWord.slice(0, 38)}', 'red' from workspaces, generate_series(1, 4) n where slug = 'blue-door'`))
  await server.ask(count(`insert into task_labels (workspace_id, project_id, task_id, label_id) select t.workspace_id, t.project_id, t.id, l.id from tasks t, labels l where t.number = 1 and l.workspace_id = t.workspace_id`))
  await server.ask(count(`update tasks set priority = 4, due_date = '2026-01-05', assignee_id = created_by where number = 1`))
  await server.lookAt(page, '/w/blue-door/p/LONGPLACE1?task=LONGPLACE1-1', 'a board')
  await page.setViewportSize({ width: 1280, height: 720 })
  await page.locator('[data-card]').first().focus()
  await page.keyboard.press('m')
  await page.getByRole('dialog').waitFor()
  await server.look(page, 'moving a task')
  await page.keyboard.press('Escape')
  // A task with everything: a long text, subtasks, comments and a history.
  const everything = readFileSync('../testdata/markdown/everything.md', 'utf8').replaceAll('LONG', longWord)
  const first = `from tasks t where t.number = 1`
  await server.ask(count(`update tasks set description = convert_from(decode('${Buffer.from(everything).toString('base64')}', 'base64'), 'UTF8') where number = 1`))
  await server.ask(count(`update tasks set parent_id = (select t.id ${first}) where number = 2`))
  await server.ask(count(`insert into comments (workspace_id, project_id, task_id, author_id, body) select t.workspace_id, t.project_id, t.id, t.created_by, 'See LONGPLACE1-2 and ${longWord}' ${first}`))
  await server.ask(
    count(
      `insert into files (workspace_id, project_id, task_id, uploaded_by, name, content_type, size_bytes, sha256, storage_key)
        select t.workspace_id, t.project_id, t.id, t.created_by, f.name, f.type, 123456789, sha256('x'), f.name ${first.replace('tasks t', `tasks t, (values ('${longWord}.pdf', 'application/pdf'), ('${longWord}.png', 'image/png')) f (name, type)`)}`.replace(/\s+/g, ' '),
    ),
  )
  for (const [path, name] of [['p/LONGPLACE1?task=LONGPLACE1-1', 'a task beside the board'], ['t/LONGPLACE1-1', 'a task']] as const) {
    await server.lookAt(page, `/w/blue-door/${path}`, name)
    await page.getByRole('link', { name: 'LONGPLACE1-2' }).first().waitFor()
  }
  await button(page, 'Edit').click()
  await expect.poll(() => page.getByRole('textbox', { name: 'Description' }).getAttribute('contenteditable'), patient).toBe('true')
  await server.look(page, 'writing a description')
  const tab = await page.context().newPage()
  await tab.goto('/w/blue-door/t/LONGPLACE1-1')
  await button(tab, 'Edit').click()
  await expect.poll(() => tab.getByRole('textbox', { name: 'Description' }).getAttribute('contenteditable'), patient).toBe('true')
  await tab.keyboard.press('ControlOrMeta+a')
  await tab.keyboard.type('Shorter')
  await button(tab, 'Save').click()
  await button(tab, 'Edit').waitFor()
  await tab.close()
  await page.getByRole('textbox', { name: 'Description' }).press('End')
  await page.keyboard.type('!')
  await button(page, 'Save').click()
  await page.getByRole('dialog').waitFor()
  await server.look(page, 'two texts')
  await button(page, 'Use theirs').click()
  await button(page, 'Write a comment').click()
  await server.look(page, 'writing a comment')
  await server.lookAt(page, '/w/blue-door/p/LONGPLACE1?layout=list&columns=key,status,labels,due_date&sort=-priority,due_date', 'a list')
  await page.setViewportSize({ width: 1280, height: 720 })
  await page.locator('[data-cell=due_date]').nth(1).click()
  await page.getByRole('menuitemradio', { name: 'Another day' }).click()
  await page.getByRole('dialog').waitFor()
  await server.look(page, 'another day', [1280])
  await page.keyboard.press('Escape')
  await server.lookAt(page, `/w/blue-door/p/LONGPLACE1?layout=list&filter=${encodeURIComponent('[{"field":"priority","op":"in","values":[1]}]')}`, 'a list without a match')
  const conditions = [{ field: 'label', op: 'any_of', values: [] }, { field: 'due_date', op: 'between', values: ['2026-01-01', 'today+7'] }, { field: 'colour', op: 'in', values: ['red'] }]
  await page.goto(`/w/blue-door/p/LONGPLACE1?filter=${encodeURIComponent(JSON.stringify(conditions))}`)
  await page.locator('[data-wrong]').first().waitFor()
  await server.look(page, 'a broken filter')
  for (const [at, name] of ['labels', 'days'].entries()) {
    await page.locator(`[data-condition="${at}"]`).click()
    await page.getByRole('dialog').waitFor()
    await server.look(page, `a filter for ${name}`)
    await page.keyboard.press('Escape')
  }

  // A task in each group: too late, today, in the coming week, later, without a day.
  await server.ask(
    count(
      `insert into tasks (workspace_id, project_id, number, type_id, status_id, title, priority, assignee_id, due_date, rank, created_by, deleted_at, deleted_by)
        select t.workspace_id, t.project_id, n + 10, t.type_id, t.status_id, t.title, n % 5, t.created_by, current_date + (array[0, 0, 3, 30, null])[n % 5 + 1], 'z' || n, t.created_by,
          case when n > 10 then now() - n % 3 * interval '1 day' end, case when n > 10 then t.created_by end from tasks t, generate_series(1, 14) n where t.number = 1`.replace(/\s+/g, ' '),
    ),
  )
  await server.lookAt(page, '/w/blue-door', 'my work')
  await page.locator('[data-task-row]').nth(10).waitFor()
  await server.lookAt(page, '/w/blue-door?task=LONGPLACE1-1', 'my work with a task')
  await server.lookAt(page, '/w/blue-door/p/LONGPLACE1/bin', 'a bin')
  await server.lookAt(page, `/w/blue-door/search?q=${longWord.slice(0, 9)}`, 'a search')
  await page.locator('[data-hit] mark').first().waitFor()
  await server.lookAt(page, `/w/blue-door/search?q=${longWord}x&status=done`, 'a search without a hit')
  for (const [key, name] of [['c', 'a new task'], ['ControlOrMeta+k', 'the search'], ['?', 'all keys']] as const) {
    await page.keyboard.press(key)
    await page.getByRole('dialog').waitFor()
    if (key === 'ControlOrMeta+k') await page.keyboard.type(longWord.slice(0, 5))
    await server.look(page, name)
    await page.keyboard.press('Escape')
    await page.getByRole('dialog').waitFor({ state: 'detached' })
  }
  server.nothingWrong(12)
})
