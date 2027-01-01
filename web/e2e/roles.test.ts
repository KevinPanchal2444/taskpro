import type { Page } from 'playwright'
import { afterAll, beforeAll, expect, test } from 'vitest'
import { button, count, focus, looking, type Looking } from './look'

let server: Looking
beforeAll(async () => void (server = await looking()), 300_000)
afterAll(() => server?.stop())

/** What stands below each heading in the margin. */
const groups = (page: Page) =>
  page.locator('[data-part]:has([data-person-row])').evaluateAll(all => all.map(part => [part.querySelector('h2')!.innerText, ...[...part.querySelectorAll('[data-person-row]')].map(r => r.querySelector('[title]')!.textContent)].join(': ')))

test('a role is made, given, explained, changed and deleted, and the log tells it', { timeout: 300_000 }, async () => {
  const { page } = await server.open()
  await server.setUp(page)
  await server.ask(count("update auth.users set name = 'Ann Lee'"))
  for (const [name, role] of [['Bob Ray', 'member'], ['Cleo Fox', 'member'], ['Dan Hill', 'admin']] as const) await server.join(name, `${name.slice(0, 3).toLowerCase()}@example.com`, { 'blue-door': role })
  await server.ask(count("insert into projects (workspace_id, key, name, visibility, created_by) select id, 'OPS', 'Operations', 'workspace', (select id from auth.users where name = 'Ann Lee') from workspaces"))
  const bob = (await server.signIn('bob@example.com', '/w/blue-door/settings/people')).page
  await bob.getByText('Cleo Fox').waitFor()
  expect(await button(bob, 'Change Cleo Fox').count()).toBe(0)
  expect(await bob.getByRole('link', { name: 'Settings' }).count()).toBe(0)

  // The role is made.
  await page.goto('/w/blue-door/settings/roles')
  await page.getByText('Guest', { exact: true }).click()
  const opened = (where: Page) => where.locator('details[open]')
  await opened(page).getByText('Save views and share them').waitFor()
  await server.look(page, 'the roles that are always there')
  const dialog = page.getByRole('dialog')
  const box = (text: string | RegExp) => dialog.getByLabel(text)
  await button(page, 'New role for the workspace').click()
  await expect.poll(() => box('See everybody in the workspace, with their mail addresses').isChecked()).toBe(true)
  expect(await box('Open the workspace and search in it').isDisabled()).toBe(true)
  await box('Give people other roles and remove them, except owners').check()
  // Without the one the other makes no sense, and with it comes back what it needs.
  await box('See everybody in the workspace, with their mail addresses').uncheck()
  expect(await box('Give people other roles and remove them, except owners').isChecked()).toBe(false)
  await box('Give people other roles and remove them, except owners').check()
  expect(await box('See everybody in the workspace, with their mail addresses').isChecked()).toBe(true)
  await button(page, 'Make role').click()
  await page.getByText('Please enter a name').waitFor()
  await server.look(page, 'a new role')
  await dialog.getByLabel('Name', { exact: true }).fill('Member')
  await button(page, 'Make role').click()
  await dialog.getByText('One of the fixed roles has this name').waitFor()
  await dialog.getByLabel('Name', { exact: true }).fill('Personnel')
  await button(page, 'Make role').click()
  await page.getByText('The role “Personnel” is there').waitFor()
  await focus(page).toBe('BUTTON New role for the workspace')
  await page.getByText('Nobody has it').waitFor()

  // Bob gets it, and may use it at once on the page that he has open.
  const give = async (who: string, entry: string, where = page) => {
    await button(where, `Change ${who}`).click()
    await where.getByRole('menuitem', { name: entry }).click()
  }
  await page.goto('/w/blue-door/settings/people')
  await give('Bob Ray', 'Give the role “Personnel”')
  await page.getByText('Bob Ray has the role “Personnel” now').waitFor()
  await expect.poll(() => groups(page)).toEqual(['Owner: Ann Lee (you)', 'Admin: Dan Hill', 'Member: Cleo Fox', 'Personnel: Bob Ray'])
  await server.look(page, 'people with a role of the workspace')
  await button(page, 'Undo').click()
  await expect.poll(() => groups(page)).toEqual(['Owner: Ann Lee (you)', 'Admin: Dan Hill', 'Member: Bob Ray, Cleo Fox'.replace(', ', ': ')])
  await give('Bob Ray', 'Give the role “Personnel”')
  await button(bob, 'Change Cleo Fox').click()
  // He has less than an admin, so he makes nobody one, and does not change one.
  expect(await bob.getByRole('menuitem').allInnerTexts()).toEqual(['What they may do', 'Make guest', 'Give the role “Personnel”', 'Remove from workspace'])
  await bob.keyboard.press('Escape')
  await button(bob, 'Change Dan Hill').click()
  expect(await bob.getByRole('menuitem').allInnerTexts()).toEqual(['What they may do'])
  await bob.keyboard.press('Escape')

  // What somebody may do, and why.
  await give('Bob Ray', 'What they may do')
  await page.getByText('Because of the role “Personnel” in the workspace').waitFor()
  await page.getByText('Give people other roles and remove them, except owners').waitFor()
  await page.getByRole('main').getByText('Operations').click()
  await page.getByText('Because the project is open to the workspace, with the role “Contributor”').waitFor()
  await server.look(page, 'what somebody may do')

  // A change counts for everybody who has the role, and one is told so before.
  await page.goto('/w/blue-door/settings/roles')
  await page.getByText('Personnel', { exact: true }).click()
  await button(page, 'Change role').click()
  await dialog.getByText('1 person gets this at once when you save.').waitFor()
  await box(/^Read the audit log/).check()
  await box('Give people other roles and remove them, except owners').uncheck()
  await server.look(page, 'changing a role')
  await button(page, 'Save role').click()
  await page.getByText('The role “Personnel” is saved').waitFor()
  await expect.poll(() => button(bob, 'Change Cleo Fox').count()).toBe(0)

  // Bob reads the log. The settings open at the first page that is for him.
  await bob.getByRole('link', { name: 'Settings' }).click()
  await bob.waitForURL('**/settings/export')
  await expect.poll(() => bob.getByRole('navigation', { name: 'Settings' }).getByRole('link').allInnerTexts()).toEqual(['Export', 'Audit log'])
  await bob.getByRole('link', { name: 'Audit log' }).click()
  await bob.getByText('Ann Lee changed the role of Bob Ray from “Member” to “Personnel”').first().waitFor()
  await bob.getByText('Ann Lee changed the role “Personnel”. It also allows now: Read the audit log: who changed what, and from where.').waitFor()
  const entries = () => bob.locator('[data-logged]').evaluateAll(all => all.map(e => e.getAttribute('data-logged')))
  expect(await entries()).toEqual(['role.updated', 'member.role_changed', 'member.role_changed', 'member.role_changed', 'role.created', 'member.joined'])
  await bob.getByText('Ann Lee changed the role “Personnel”. It also allows now').click()
  await opened(bob).getByText('"audit.read"').waitFor()
  await bob.getByText('from 127.0.0.1').or(bob.getByText('from ::1')).first().waitFor()
  await server.look(bob, 'the audit log')
  await bob.getByLabel('About').selectOption('Roles')
  await expect.poll(entries).toEqual(['role.updated', 'role.created'])
  await bob.getByLabel('Person').selectOption('Cleo Fox')
  await bob.getByText('Nothing here fits.').waitFor()
  await server.look(bob, 'the audit log, nothing found')
  await bob.reload()
  await bob.getByText('Nothing here fits.').waitFor() // the filter stands in the address
  await bob.getByLabel('Person').selectOption('Everybody')
  await bob.getByLabel('To').fill('2020-01-01')
  await bob.getByText('Nothing here fits.').waitFor()
  await bob.getByLabel('To').fill('')

  // A role for projects.
  await button(page, 'New role for projects').click()
  await dialog.getByLabel('Name', { exact: true }).fill('Requester')
  for (const not of ['Change, move and link tasks', 'Add files, and delete their own']) await box(not).uncheck()
  expect(await box('Put tasks into the bin and bring them back').isChecked()).toBe(false)
  await button(page, 'Make role').click()
  await page.getByText('The role “Requester” is there').waitFor()
  // The open log hears of it by itself.
  await bob.getByText('Ann Lee made the role “Requester”.').waitFor()

  // Whoever had the role needs another one. Bob's open log hears of it, and then is no longer for him.
  await button(page, 'Delete role').click()
  await dialog.getByText('1 person has this role and needs another one.').waitFor()
  await dialog.getByRole('button', { name: 'Delete role' }).click()
  await dialog.getByText('Please choose a role for them').waitFor()
  await server.look(page, 'deleting a role')
  await dialog.getByLabel('They get the role').selectOption('Guest')
  await dialog.getByRole('button', { name: 'Delete role' }).click()
  await page.getByText('The role “Personnel” is deleted').waitFor()
  await focus(page).toBe('BUTTON New role for the workspace')
  await bob.getByText('This page does not exist').waitFor()
  expect(await server.ask("select m.role || ' ' || (m.role_id is null)::text from workspace_members m join auth.users u on u.id = m.user_id where u.name = 'Bob Ray'")).toBe('guest true')


  // Somebody who may only ask for things in a project.
  await page.goto('/w/blue-door/p/OPS/settings/people')
  await give('Cleo Fox', 'Give the role “Requester”')
  await page.getByText('Cleo Fox has the role “Requester” now').waitFor()
  await server.look(page, 'people of a project with a role of the workspace')
  await button(page, 'Add people').click()
  await dialog.getByLabel('Dan Hill').check()
  await dialog.getByLabel('Role').selectOption('Requester')
  await dialog.getByRole('button', { name: 'Add people' }).click()
  await page.getByText('Dan Hill is added').waitFor()
  await expect.poll(() => groups(page)).toContain('Requester: Cleo Fox: Dan Hill')
  await page.goto('/w/blue-door/settings/roles')
  await page.getByText('2 people in 1 project').waitFor()
})
