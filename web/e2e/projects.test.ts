import { afterAll, beforeAll, expect, test } from 'vitest'
import { person } from './keyboard'
import { start } from './server'

let server: Awaited<ReturnType<typeof start>>
beforeAll(async () => void (server = await start()), 300_000)
afterAll(() => server?.stop())

const password = 'seven quiet harbours'
const count = (change: string) => `with changed as (${change} returning 1) select count(*)::text from changed`
/** Somebody with the password of Ann. */
async function join(name: string, email: string, role: string) {
  await server.ask(count(`insert into auth.users (name, email, password_hash) select '${name}', '${email}', password_hash from auth.users where is_instance_admin`))
  await server.ask(count(`insert into workspace_members (workspace_id, user_id, role) select w.id, u.id, '${role}' from workspaces w, auth.users u where u.email = '${email}'`))
}
async function signIn(email: string, to: string) {
  const somebody = await person(server.browser, server.address)
  await somebody.page.goto(`/sign-in?to=${to}`)
  await somebody.field('Mail address', email)
  await somebody.field('Password', password)
  await somebody.press('Enter')
  await somebody.arrives(`**${to}`)
  return somebody
}
/** One of the settings of a project. "People" stands in the navigation of the workspace too. */
async function settings(somebody: Awaited<ReturnType<typeof person>>, name: string) {
  await somebody.to(somebody.page.getByRole('navigation', { name: 'Settings of the project' }).getByRole('link', { name, exact: true }))
  await somebody.press('Enter')
}
const projects = `select string_agg(concat_ws(' ', key, name, visibility, case when archived_at is null then 'active' else 'archived' end, case when deleted_at is not null then 'deleted' end), ', ' order by key) from projects`
const people = `select string_agg(u.name || ' ' || m.role, ', ' order by u.name) from project_members m join auth.users u on u.id = m.user_id`
const statuses = `select string_agg(name || ' ' || category || ' ' || color, ', ' order by position) from statuses`

test('a private project with two people and a status, archived, brought back, deleted and restored, with the keyboard alone and 320 px wide', { timeout: 180_000 }, async () => {
  const ann = await person(server.browser, server.address)
  await ann.page.goto(`/setup#${server.setup}`)
  await ann.field('Your name', 'Ann Lee')
  await ann.field('Mail address', 'ann@example.com')
  await ann.field('Password', password)
  await ann.press('Enter')
  await ann.field('Name of the workspace', 'Blue Door')
  await ann.press('Enter')
  await ann.arrives('**/w/blue-door')
  await join('Bob Ray', 'bob@example.com', 'member')
  await join('Cat Moss', 'cat@example.com', 'member')
  await join('Dan Olsen', 'dan@example.com', 'admin')
  const choose = async (menu: string, entry: string) => {
    await ann.button(menu)
    await ann.to(ann.page.getByRole('menuitem', { name: entry, exact: true }), 'ArrowDown')
    await ann.press('Enter')
  }

  // The name is enough: the key follows it.
  await ann.link('Projects')
  await ann.sees('There is no project yet')
  await ann.button('Create project')
  await ann.field('Name of the project', 'Night shift')
  expect(await ann.page.getByLabel('Key', { exact: true }).inputValue()).toBe('NS')
  await ann.to(ann.page.getByRole('radio', { name: 'Open to the workspace' }))
  await ann.press('ArrowDown')
  await ann.press('Enter')
  await ann.arrives('**/w/blue-door/p/NS')
  expect(await server.ask(projects)).toBe('NS Night shift private active')

  await ann.link('Settings of the project')
  await settings(ann, 'People')
  await ann.arrives('**/p/NS/settings/people')
  await ann.sees('Only you can see this project.')
  await ann.button('Add people')
  await ann.to(ann.page.getByRole('checkbox', { name: 'Bob Ray' }))
  await ann.press('Space')
  await ann.to(ann.page.getByRole('checkbox', { name: 'Cat Moss' }))
  await ann.press('Space')
  await ann.to(ann.page.getByLabel('Role', { exact: true }))
  await ann.page.keyboard.type('Comm')
  await ann.to(ann.page.getByRole('dialog').getByRole('button', { name: 'Add people' }))
  await ann.press('Enter')
  await ann.sees('2 people are added')
  await ann.sees('Only the 3 people below can see this project.')
  expect(await server.ask(people)).toBe('Ann Lee manager, Bob Ray commenter, Cat Moss commenter')
  await choose('Change Cat Moss', 'Make contributor')
  await ann.sees('Cat Moss is a contributor now')

  await settings(ann, 'Statuses')
  await ann.button('Add status')
  await ann.field('Name of the status', 'done')
  await ann.to(ann.page.getByRole('dialog').getByRole('button', { name: 'Add status' }))
  await ann.press('Enter')
  await ann.sees('This project has a status with this name already')
  await ann.field('Name of the status', 'Waiting')
  await ann.press('Enter')
  await ann.sees('Status Waiting added')
  await choose('Change the status Waiting', 'Move up')
  await ann.sees('Waiting is number 3 of 4 now')
  expect(await server.ask(statuses)).toBe('To do todo gray, In progress in_progress blue, Waiting in_progress blue, Done done green')

  // A task with this status decides that another one is needed.
  await server.ask(count(`insert into tasks (workspace_id, project_id, number, title, type_id, status_id, rank, created_by)
    select p.workspace_id, p.id, 1, 'Count the lamps', (select id from task_types where workspace_id = p.workspace_id limit 1), s.id, 'm', (select id from auth.users where name = 'Ann Lee')
    from projects p join statuses s on s.project_id = p.id where s.name = 'Waiting'`.replace(/\s+/g, ' ')))
  await choose('Change the status Waiting', 'Delete status')
  await ann.button('Delete status')
  await ann.sees('Tasks with this status: 1, those in the bin included')
  await ann.to(ann.page.getByLabel('Its tasks get'))
  await ann.page.keyboard.type('To do')
  await ann.button('Delete status')
  await ann.sees('Status Waiting deleted')
  expect(await server.ask(`select s.name from tasks t join statuses s on s.id = t.status_id`)).toBe('To do')

  // Whoever is in it sees at once that it was archived, and can still read it.
  const bob = await signIn('bob@example.com', '/w/blue-door/projects')
  await bob.sees('Night shift')
  await settings(ann, 'General')
  await ann.button('Archive project')
  await ann.sees('Night shift is archived')
  await bob.page.getByText('Archived', { exact: true }).waitFor({ timeout: 2_000 })
  expect(await server.ask(projects)).toBe('NS Night shift private archived')
  await ann.button('Bring project back')
  await ann.sees('Night shift is back')
  expect(await server.ask(projects)).toBe('NS Night shift private active')
  await bob.page.getByText('Active', { exact: true }).waitFor({ timeout: 2_000 })

  await ann.button('Delete project')
  await ann.button('Delete project')
  await ann.arrives('**/w/blue-door/projects')
  await ann.button('Restore Night shift')
  await ann.sees('Night shift is restored')
  expect(await server.ask(projects)).toBe('NS Night shift private active')

  // An administrator knows that it exists, and can come in, but not unseen.
  const dan = await signIn('dan@example.com', '/w/blue-door/projects')
  await dan.sees('Manager: Ann Lee')
  await dan.page.goto('/w/blue-door/p/NS')
  await dan.sees('This page does not exist, or you may not see it')
  await dan.page.goto('/w/blue-door/projects')
  await ann.link('Night shift')
  await ann.link('Settings of the project')
  await settings(ann, 'People')
  await dan.button('Join Night shift')
  await dan.arrives('**/w/blue-door/p/NS')
  await ann.page.getByText('Only the 4 people below can see this project.').waitFor({ timeout: 2_000 })

  // Whoever is taken out of a private project sees it no longer.
  await bob.link('Night shift')
  await bob.sees('Count the lamps')
  await choose('Change Bob Ray', 'Take the role away')
  await ann.sees('Bob Ray has no role of their own here any more')
  await bob.sees('This page does not exist, or you may not see it')
  expect([ann.faults, bob.faults, dan.faults]).toEqual([[], [], []])
})

test('a guest is invited into one project and sees nothing else', { timeout: 90_000 }, async () => {
  const ann = await signIn('ann@example.com', '/w/blue-door/p/NS/settings/people')
  await ann.button('Invite a guest')
  await ann.field('Mail addresses', 'eve@example.com')
  await ann.button('Send invitation')
  await ann.sees('Invitation sent to eve@example.com')
  await ann.page.goto('/w/blue-door/projects')
  await ann.button('Create project')
  await ann.field('Name of the project', 'Open day')
  await ann.press('Enter')
  await ann.arrives('**/w/blue-door/p/OD')
  await ann.link('Settings of the project')
  await settings(ann, 'People')
  await ann.sees('Everybody in Blue Door can see this project and change its tasks.')

  const eve = await person(server.browser, server.address)
  await eve.page.goto((await server.mail()).path)
  await eve.field('Your name', 'Eve Hart')
  await eve.field('Password', password)
  await eve.press('Enter')
  await eve.arrives('**/w/blue-door')
  await eve.link('Projects')
  await eve.sees('Night shift')
  expect(await eve.page.getByText('Open day').count()).toBe(0)
  await eve.page.goto('/w/blue-door/p/OD')
  await eve.sees('This page does not exist, or you may not see it')

  await ann.page.goto('/w/blue-door/p/NS/settings/people')
  await ann.sees('Guest: Eve Hart.')
  expect([ann.faults, eve.faults]).toEqual([[], []])
})
