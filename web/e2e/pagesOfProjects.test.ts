import { afterAll, beforeAll, expect, test } from 'vitest'
import { button, count, focus, longAddress, longPerson, longPlace, longWord, looking, type Looking } from './look'

let server: Looking
beforeAll(async () => {
  server = await looking()
  await server.setUp((await server.open()).page)
}, 60_000)
afterAll(() => server?.stop())

test('projects, their settings and their dialogs', { timeout: 240_000 }, async () => {
  const guest = longPerson.replace('Maximiliana', 'Gerda')
  await server.join(longPerson.replace('Maximiliana', 'Philippa'), longAddress('pia'), { 'blue-door': 'member' })
  await server.join(guest, longAddress('gerda'), { 'blue-door': 'guest' })
  const { page } = await server.signIn('ann@example.com', '/w/blue-door')
  await server.lookAt(page, '/w/blue-door/projects', 'projects, none yet')
  await button(page, 'Create project').click()
  await page.getByLabel('Key', { exact: true }).fill('1')
  await page.getByRole('dialog').getByRole('button', { name: 'Create project' }).click()
  await page.getByText('Give the project a name').waitFor()
  await server.look(page, 'new project with faults')
  await page.getByLabel('Name of the project').fill(longPlace)
  await page.getByLabel('Key', { exact: true }).fill('LONGPLACE1')
  await page.getByLabel('Name of the project').press('Enter')
  await page.waitForURL('**/p/LONGPLACE1')
  await focus(page).toBe(`H1 ${longPlace}`)
  await server.look(page, 'a project')
  await server.lookAt(page, '/w/blue-door/p/LONGPLACE1/settings/people', 'people of a project')
  await button(page, 'Add people').click()
  await page.getByRole('checkbox', { name: 'Gerda' }).check()
  await server.look(page, 'adding people')
  await page.getByRole('dialog').getByRole('button', { name: 'Add people' }).click()
  await page.getByText(`Guest: ${guest}.`).waitFor()
  await server.look(page, 'people of a project with a guest')
  await button(page, 'Change who can see it').click()
  await page.getByRole('dialog').waitFor()
  await server.look(page, 'who can see a project')
  await page.keyboard.press('Escape')
  await button(page, 'Invite a guest').click()
  await page.getByRole('dialog').waitFor()
  await server.look(page, 'inviting a guest')

  await server.lookAt(page, '/w/blue-door/p/LONGPLACE1/settings/statuses', 'statuses')
  await button(page, 'Add status').click()
  await page.getByLabel('Name of the status').fill(longWord.slice(0, 40))
  await server.look(page, 'a new status')
  await page.getByRole('dialog').getByRole('button', { name: 'Add status' }).click()
  await button(page, `Change the status ${longWord.slice(0, 40)}`).click()
  await page.getByRole('menuitem', { name: 'Delete status' }).click()
  await server.look(page, 'deleting a status')

  await server.lookAt(page, '/w/blue-door/p/LONGPLACE1/settings/general', 'settings of a project')
  await button(page, 'Delete project').click()
  await page.getByRole('dialog').waitFor()
  await server.look(page, 'deleting a project')
  await page.keyboard.press('Escape')
  await button(page, 'Archive project').click()
  await button(page, 'Bring project back').waitFor()
  await server.look(page, 'settings of an archived project')

  // One of each kind, and with 30 their first letters stand in the margin.
  await server.ask(
    count(
      `insert into projects (workspace_id, key, name, visibility, created_by, deleted_at) select w.id, 'K' || n, case when n = 1 then '${longPlace}' else chr(64 + n % 26) || ' project' end, case when n % 7 = 1 then 'private' else 'workspace' end, u.id, case when n = 9 then now() end from generate_series(1, 40) n, workspaces w, auth.users u where w.slug = 'blue-door' and u.email = 'ann@example.com'`,
    ),
  )
  await server.lookAt(page, '/w/blue-door/projects', 'many projects')
  await page.setViewportSize({ width: 1280, height: 720 })
  const entry = page.getByRole('navigation').first().getByRole('link', { name: 'Y project' })
  expect(await entry.count()).toBe(0) // ten others come before it
  await button(page, 'Y project is a favourite').click()
  await entry.waitFor()
  await page.reload()
  await entry.waitFor()
  server.nothingWrong(12)
})
