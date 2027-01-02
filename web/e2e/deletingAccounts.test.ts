import { readFile } from 'node:fs/promises'
import { afterAll, beforeAll, expect, test } from 'vitest'
import { button, count, longAddress, longPerson, longPlace, looking, password, patient, type Looking } from './look'

let server: Looking
beforeAll(async () => void (server = await looking()), 300_000)
afterAll(() => server?.stop())

const eve = longPerson.replace('Maximiliana', 'Karolina')

test('somebody takes a copy of their data and deletes the account, and an administrator deletes another one', { timeout: 240_000 }, async () => {
  const { page } = await server.open()
  await server.setUp(page)
  await page.setViewportSize({ width: 1280, height: 720 })
  await server.ask(count(`insert into workspaces (name, slug) values ('${longPlace}', 'second'), ('Shared', 'shared')`))
  await server.ask(count(`insert into workspace_counters (workspace_id) select id from workspaces where slug <> 'blue-door'`))
  await server.join(eve, longAddress('eve'), { second: 'owner', shared: 'owner', 'blue-door': 'member' })
  await server.join('Bob Ray', 'bob@example.com', { shared: 'member', 'blue-door': 'member' })
  const { page: at } = await server.signIn(longAddress('eve'), '/account/profile')

  await button(at, 'Prepare a copy').click()
  const waiting = at.waitForEvent('download', { timeout: 30_000 })
  await at.getByRole('link', { name: 'Download “Your data”' }).click({ timeout: 30_000 })
  const copy = JSON.parse(await readFile(await (await waiting).path(), 'utf8')) as { profile: { email: string }; workspaces: unknown[] }
  expect([copy.profile.email, copy.workspaces.length]).toEqual([longAddress('eve'), 3])

  // Bob is in one of her workspaces, so he has to become its owner first.
  await button(at, 'Delete my account').click()
  await at.getByText('Shared needs another owner first.').waitFor()
  await server.look(at, 'deleting an account, something is in the way')
  await button(at, 'Close').click()
  expect(await server.ask(count(`update workspace_members m set role = 'owner' from auth.users u where u.id = m.user_id and u.email = 'bob@example.com' and m.workspace_id = (select id from workspaces where slug = 'shared')`))).toBe('1')
  await button(at, 'Delete my account').click()
  const dialog = at.getByRole('dialog')
  await dialog.getByText(`Nobody else is in ${longPlace}. It is deleted with your account.`).waitFor()
  await dialog.getByRole('textbox').fill('bob@example.com')
  await dialog.getByRole('button', { name: 'Delete my account' }).click()
  await dialog.getByText(`This is not ${longAddress('eve')}`).waitFor()
  await server.look(at, 'deleting an account')
  await server.ask(count(`update auth.sessions set confirmed_at = now() - interval '1 hour'`))
  await dialog.getByRole('textbox').fill(longAddress('eve'))
  await dialog.getByRole('button', { name: 'Delete my account' }).click()
  await at.getByText('This is a sensitive change.').waitFor()
  await at.getByLabel('Password', { exact: true }).fill(password)
  await at.keyboard.press('Enter')
  await at.waitForURL('**/sign-in')
  await at.getByText('Your account is deleted.').waitFor()
  await server.look(at, 'after deleting an account')
  await at.getByLabel('Mail address').fill(longAddress('eve'))
  await at.getByLabel('Password', { exact: true }).fill(password)
  await at.keyboard.press('Enter')
  await at.locator('[aria-invalid=true]').first().waitFor()
  await at.reload()
  await at.getByLabel('Mail address').waitFor()
  expect(await at.getByText('Your account is deleted.').count()).toBe(0)

  await page.goto('/admin/people')
  await page.getByText('bob@example.com').waitFor()
  expect(await page.locator('[data-account]').count()).toBe(2)
  const open = async () => {
    await button(page, 'Actions for Bob Ray').click()
    await page.getByRole('menuitem', { name: 'Delete account' }).click()
  }
  await open()
  await page.getByText('Nobody else is in Shared. It is deleted with the account.').waitFor()
  await server.look(page, 'administration, deleting an account')
  await page.getByRole('dialog').getByRole('textbox').fill('bob@example.com')
  await page.getByRole('dialog').getByRole('button', { name: 'Delete account' }).click()
  await page.getByLabel('Password', { exact: true }).fill(password)
  await page.keyboard.press('Enter')
  await page.getByText('The account of Bob Ray is deleted').waitFor()
  await expect.poll(() => page.locator('[data-account]').count(), patient).toBe(1)
  await page.goto('/admin/workspaces?q=shared')
  await page.getByText('Nobody is in it any more, so it cannot be restored.').waitFor()
  expect(await button(page, 'Restore Shared').count()).toBe(0)
  await server.look(page, 'administration, a workspace that went with an account')
  expect(await server.ask(`select count(*)::text from auth.users where name = 'Deleted person' and deleted_at is not null`)).toBe('2')
})
