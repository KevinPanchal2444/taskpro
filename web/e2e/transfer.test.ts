import { afterAll, beforeAll, expect, test } from 'vitest'
import { filled, type Filled, type Somebody } from './filled'

let server: Filled
beforeAll(async () => void (server = await filled()), 300_000)
afterAll(() => server?.stop(), 60_000)

const keys = ({ page }: Somebody) => page.locator('[data-row]').getByText(/^[A-Z]+-\d+$/).allInnerTexts()
const gone = ({ page }: Somebody) => page.getByRole('dialog').waitFor({ state: 'detached' })

test('a task goes to another project and back, after a look at what changes', { timeout: 120_000 }, async () => {
  await server.project('OPS', 4)
  await server.project('YARD', 2)
  await server.put(`update projects set visibility = 'private' where key = 'YARD'`)
  await server.put(`insert into project_members (workspace_id, project_id, user_id, role) select p.workspace_id, p.id, u.id, 'contributor' from projects p, auth.users u where p.key = 'YARD' and u.name = 'Ann Lee'`)
  await server.put(`insert into custom_fields (workspace_id, name, kind) select id, 'Room', 'text' from workspaces`)
  await server.put(`insert into project_fields (workspace_id, project_id, field_id, position) select p.workspace_id, p.id, f.id, 1 from projects p, custom_fields f where p.key = 'OPS'`)
  await server.put(`update tasks set custom = (select jsonb_build_object(id, 'Cellar') from custom_fields), assignee_id = (select id from auth.users where name = 'Bob Ray') where title = 'Task 1' and project_id = (select id from projects where key = 'OPS')`)
  await server.put(`update tasks set parent_id = (select t.id from tasks t join projects p on p.id = t.project_id where p.key = 'OPS' and t.number = 1) where title = 'Task 2' and project_id = (select id from projects where key = 'OPS')`)
  await server.put(`insert into comments (workspace_id, project_id, task_id, author_id, body) select t.workspace_id, t.project_id, t.id, t.created_by, 'See OPS-1 for more' from tasks t join projects p on p.id = t.project_id where p.key = 'OPS' and t.number = 3`)
  const ann = await server.signIn('ann@example.com', '/w/blue-door/t/OPS-1')
  const bob = await server.signIn('bob@example.com', '/w/blue-door/p/OPS?layout=list')
  await expect.poll(() => keys(bob)).toEqual(['OPS-1', 'OPS-2', 'OPS-3', 'OPS-4'])

  // Nothing happens before somebody has seen what changes.
  await ann.button('More')
  await ann.choose('Move to another project')
  const dialog = ann.page.getByRole('dialog')
  await dialog.getByLabel('Project').selectOption({ label: 'Project YARD' })
  await ann.sees('2 tasks move, with all subtasks. Their old keys keep working.')
  await ann.sees('Not shown there, but kept: Room.')
  await ann.sees('Cannot see that project: Bob Ray. It concerns Bob Ray, who does the task, watches it or is named in it.')
  // Task 1 is in progress and Task 2 is done. Each status has one of the same name there, and another one can be chosen.
  expect(await dialog.getByLabel('In progress becomes').locator('option:checked').innerText()).toBe('In progress')
  await dialog.getByLabel('In progress becomes').selectOption({ label: 'To do' })
  await dialog.getByRole('button', { name: 'Move', exact: true }).press('Enter')
  await ann.sees('OPS-1 is now YARD-3 in Project YARD')
  await gone(ann)
  await ann.sees(/moved it here, where OPS-1 became YARD-3/)
  expect(await ann.page.locator('[data-field="status_id"]').innerText()).toContain('To do')
  await expect.poll(() => keys(bob), { message: 'Bob does not see the other project' }).toEqual(['OPS-3', 'OPS-4'])

  // The old key works in the address, in the search, and in an old comment that somebody follows by hand.
  await ann.page.goto('/w/blue-door/t/OPS-2')
  await ann.page.getByRole('heading', { name: 'Task 2' }).waitFor()
  await ann.page.getByRole('navigation', { name: 'Where this task belongs' }).getByText('YARD-4').waitFor()
  await ann.page.goto('/w/blue-door/search')
  await ann.field('Words, a key or a number', 'OPS-1')
  await ann.press('Enter')
  await ann.arrives('**/t/YARD-3')
  await bob.page.goto('/w/blue-door/t/OPS-1')
  await bob.sees('This page does not exist, or you may not see it')

  // Back again: its value is there as before.
  await ann.page.goto('/w/blue-door/t/OPS-1')
  await ann.button('More')
  await ann.choose('Move to another project')
  await ann.page.getByRole('dialog').getByLabel('Project').selectOption({ label: 'Project OPS' })
  await ann.sees('2 tasks move')
  await ann.page.getByRole('dialog').getByRole('button', { name: 'Move', exact: true }).press('Enter')
  await ann.sees('YARD-3 is now OPS-5 in Project OPS')
  await gone(ann)
  await ann.sees('Cellar')

  // Several from a list. They leave it, and the bar stays for the next ones.
  await ann.page.goto('/w/blue-door/p/OPS?layout=list')
  await ann.button('Choose tasks')
  for (const key of ['OPS-3', 'OPS-4']) await ann.page.getByRole('checkbox', { name: new RegExp(`^${key} `) }).check()
  await ann.sees('2 tasks chosen')
  await ann.to(ann.page.locator('[data-many]').getByRole('button', { name: 'Move to another project' }))
  await ann.press('Enter')
  await ann.page.getByRole('dialog').getByRole('button', { name: 'Move', exact: true }).press('Enter')
  await ann.sees('Choose the project')
  await ann.page.getByRole('dialog').getByLabel('Project').selectOption({ label: 'Project YARD' })
  await ann.sees('2 tasks move')
  await ann.page.getByRole('dialog').getByRole('button', { name: 'Move', exact: true }).press('Enter')
  await ann.sees('2 tasks moved to Project YARD')
  await gone(ann)
  await expect.poll(() => keys(ann)).toEqual(['OPS-5', 'OPS-6'])
  await ann.sees('Choose tasks with the boxes')
  expect([...ann.faults, ...bob.faults]).toEqual([])
})
