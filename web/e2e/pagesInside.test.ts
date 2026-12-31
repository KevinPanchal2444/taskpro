import { afterAll, beforeAll, expect, test } from 'vitest'
import { button, comeBack, count, focus, longAddress, longPerson, longPlace, password, patient, looking, type Looking } from './look'

let server: Looking
beforeAll(async () => {
  server = await looking()
  await server.setUp((await server.open()).page)
}, 60_000)
afterAll(() => server?.stop())

test('of somebody who is signed in', { timeout: 240_000 }, async () => {
  await server.join(longPerson.replace('Maximiliana', 'Karolina'), longAddress('kim'), { 'blue-door': 'admin' })
  const { page } = await server.open()
  await page.goto('/sign-in?to=/w/new')
  await page.getByLabel('Mail address').fill('ann@example.com')
  await page.getByLabel('Password', { exact: true }).fill(password)
  await page.keyboard.press('Enter')
  await page.waitForURL('**/w/new')
  await focus(page).toBe('H1 New workspace') // after signing in
  await server.look(page, 'new workspace')
  await page.getByLabel('Name of the workspace').fill('Red Door')
  await button(page, 'Create workspace').click()
  await page.waitForURL('**/w/red-door')
  await focus(page).toBe('H1 My work')

  await server.lookAt(page, '/', 'your workspaces')
  await server.lookAt(page, '/w/nowhere', 'a page that does not exist')
  await server.lookAt(page, '/w/blue-door', 'my work, nothing yet')
  await page.setViewportSize({ width: 320, height: 720 })
  await button(page, 'Account and appearance').click()
  await server.look(page, 'the panel of the person', [320])
  await page.keyboard.press('Escape')
  await page.setViewportSize({ width: 1280, height: 720 })
  expect(await button(page, `${longPlace}, choose a workspace`).getAttribute('aria-haspopup'), 'it opens a panel with links and no menu').toBe('dialog')
  await button(page, `${longPlace}, choose a workspace`).click()
  await server.look(page, 'the panel of the workspaces', [1280])

  await page.goto('/w/blue-door/settings/people')
  await button(page, 'Invite people').click()
  await page.getByLabel('Mail addresses').fill(longAddress('fay'))
  await button(page, 'Send invitation').click()
  await server.mail()
  await server.lookAt(page, '/w/blue-door/settings/people')
  await button(page, 'Invite people').click()
  await page.getByLabel('Mail addresses').fill('eve@')
  await button(page, 'Send invitation').click()
  await page.getByText('Not an address: eve@').waitFor()
  await server.look(page, 'inviting')
  await page.getByLabel('Mail addresses').fill(longAddress('kim'))
  await button(page, 'Send invitation').click()
  await page.getByText('belongs to the workspace already').waitFor()
  await server.look(page, 'results of inviting')
  await button(page, 'Close').click()
  const invitation = { id: 'i', email: longAddress('eve'), role: 'member', expires_at: '2030-01-01T00:00:00Z', link: `${server.address}/invite#copied` }
  const items = [{ email: longAddress('eve'), result: 'sent', invitation }]
  await page.route('**/invitations', route => route.fulfill({ headers: { 'Taskpro-Request-Id': 'r1' }, json: { items } }))
  await button(page, 'Invite people').click()
  await page.getByLabel('Mail addresses').fill(longAddress('eve'))
  await button(page, 'Send invitation').click()
  await page.getByLabel(`Link for ${longAddress('eve')}`, { exact: true }).waitFor()
  await server.look(page, 'links to copy')
  await button(page, 'Close').click()
  await button(page, /^Change Karolina/).click()
  await page.getByRole('menuitem', { name: 'Remove from workspace' }).click()
  await server.look(page, 'removing somebody')

  await server.lookAt(page, '/w/blue-door/settings/general')
  await button(page, 'Delete workspace').click()
  await page.getByRole('dialog').waitFor()
  await server.look(page, 'deleting a workspace')
  await server.lookAt(page, '/account/profile')
  await button(page, `Leave workspace ${longPlace}`).click()
  await page.getByRole('dialog').waitFor()
  await server.look(page, 'leaving a workspace')
  await server.lookAt(page, '/account/security')
  await server.lookAt(page, '/account/notifications')
  await server.lookAt(page, '/account/sessions')
  await button(page, 'Sign out everywhere else').waitFor() // there is another session to look at

  await page.route('**/auth/sign-out', route => route.abort())
  await button(page, `${longPerson}, your account`).click()
  await button(page, 'Sign out').click()
  await page.getByText('The server did not confirm that you are signed out').waitFor()
  await server.look(page, 'signing out without the server')

  await server.ask(count(`update auth.sessions set confirmed_at = now() - interval '1 hour' where ended_at is null`))
  await page.goto('/account/profile')
  await page.getByLabel('New address').fill(longAddress('ann'))
  await button(page, 'Change address').click()
  await page.getByText('Confirm that it is you').waitFor()
  await server.look(page, 'the password again')
  await page.keyboard.press('Escape')
  await server.ask(count(`update auth.sessions set ended_at = now() where ended_at is null`))
  await button(page, 'Change address').click()
  await page.getByText('You were signed out').waitFor()
  await server.look(page, 'signing in again')

  const headers = { 'Taskpro-Request-Id': 'r1', 'Content-Type': 'application/problem+json' }
  await page.route('**/api/v1/me', route => route.fulfill({ status: 500, headers, body: '{"code":"internal"}' }))
  await server.lookAt(page, '/account/profile', 'a page that failed')
  await page.getByText('Request r1').waitFor()
  server.nothingWrong(20)
})

test('two people in the same settings: each saves only what they changed, and sees what the other did', { timeout: 120_000 }, async () => {
  await server.ask(count(`update workspaces set name = 'Blue Door' where slug = 'blue-door'`))
  await server.join('Bob Ray', 'bob@example.com', { 'blue-door': 'admin' })
  const settings = '/w/blue-door/settings/general'
  const [ann, bob] = [await server.signIn('ann@example.com', settings), await server.signIn('bob@example.com', settings)]
  const save = async ({ page }: typeof ann) => {
    const answer = page.waitForResponse(r => r.request().method() === 'PATCH')
    await button(page, 'Save workspace').click()
    expect((await answer).status()).toBe(200)
  }
  await bob.page.getByLabel('Name of the workspace').fill('Green Door')
  await bob.page.getByLabel('Part of the address').fill('green-door')
  await save(bob)
  await ann.page.getByLabel('Members may create projects').click()
  await save(ann)
  const now = `select concat_ws(' ', name, slug, members_create_projects) from workspaces where slug <> 'red-door'`
  expect(await server.ask(now)).toBe('Green Door green-door f')
  // The answer has brought what Bob did.
  await expect.poll(() => ann.page.getByLabel('Name of the workspace').inputValue(), patient).toBe('Green Door')

  // What somebody is typing stays, and the field beside it follows.
  await bob.page.getByLabel('Part of the address').fill('blue-door')
  await ann.page.getByLabel('Name of the workspace').fill('Yellow Door')
  await save(ann)
  await comeBack(bob.page, () => bob.page.getByLabel('Name of the workspace').inputValue()).toBe('Yellow Door')
  expect(await bob.page.getByLabel('Part of the address').inputValue()).toBe('blue-door')
  await save(bob)
  expect(await server.ask(now)).toBe('Yellow Door blue-door f')

  // The same in the profile of one person in two tabs.
  const [one, two] = [await server.signIn('bob@example.com', '/account/profile'), bob]
  await two.page.goto('/account/profile')
  await one.page.getByLabel('Your name').fill('Robert Ray')
  await button(one.page, 'Save profile').click()
  await one.page.getByText('Profile saved').waitFor()
  await two.page.getByLabel('Time zone').fill('Europe/Berlin')
  await button(two.page, 'Save profile').click()
  await two.page.getByText('Profile saved').waitFor()
  expect(await server.ask(`select name || ' ' || timezone from auth.users where email = 'bob@example.com'`)).toBe('Robert Ray Europe/Berlin')
  expect([ann.faults, bob.faults, one.faults]).toEqual([[], [], []])
})

test('two steps back in the history show the settings of that workspace, and deleting asks for the name each time', { timeout: 120_000 }, async () => {
  const { page, faults } = await server.signIn('ann@example.com', '/w/red-door/settings/general')
  await page.setViewportSize({ width: 1280, height: 720 })
  await button(page, 'Red Door, choose a workspace').click()
  await page.getByRole('link', { name: 'Yellow Door' }).click()
  await button(page, 'Yellow Door, choose a workspace').waitFor() // The address changes first, and until now "Settings" are those of the old one.
  await page.getByRole('link', { name: 'Settings' }).click()
  const name = page.getByLabel('Name of the workspace')
  await expect.poll(() => name.inputValue(), patient).toBe('Yellow Door')
  await name.fill('Purple Door') // which must not reach the other workspace
  await page.evaluate(() => history.go(-2))
  await page.waitForURL('**/w/red-door/settings/general')
  await expect.poll(() => name.inputValue(), patient).toBe('Red Door')

  const dialog = page.getByRole('dialog')
  await button(page, 'Delete workspace').click()
  await dialog.getByLabel('Name of the workspace').fill('Red Door')
  await button(page, 'Keep workspace').click()
  await dialog.waitFor({ state: 'detached' })
  await button(page, 'Delete workspace').click()
  expect(await dialog.getByLabel('Name of the workspace').inputValue()).toBe('')
  await dialog.getByLabel('Name of the workspace').fill('Red Door')
  await page.keyboard.press('Enter')
  await page.waitForURL('**/w/blue-door')
  await page.getByText('The workspace "Red Door" is deleted').waitFor()
  await focus(page).toBe('H1 My work')
  expect(faults).toEqual([])
})

test('nobody is offered a new workspace who may not make one', { timeout: 120_000 }, async () => {
  const { page } = await server.signIn('bob@example.com', '/w/blue-door')
  await button(page, 'Account and appearance').click()
  await page.getByRole('link', { name: 'Your account' }).waitFor()
  expect(await page.getByRole('link', { name: 'New workspace' }).count()).toBe(0)
  await page.goto('/w/new')
  await page.getByText('This page does not exist, or you may not see it').waitFor()

  await page.goto('/account/profile')
  await button(page, 'Leave workspace Yellow Door').click()
  await button(page, 'Leave workspace').click()
  const none = 'Somebody who works in one can invite you.'
  await page.getByText(none).waitFor()
  await page.goto('/')
  await page.getByText(none).waitFor()
  expect(await page.getByRole('link', { name: 'New workspace' }).count()).toBe(0)
})

test('whoever was removed sees nothing of the workspace after the next request', { timeout: 120_000 }, async () => {
  await server.join('Cy Fox', 'cy@example.com', { 'blue-door': 'member' })
  const { page, faults } = await server.signIn('cy@example.com', '/w/blue-door/settings/people')
  await page.getByText('ann@example.com').waitFor()
  await server.ask(count(`update workspace_members set removed_at = now() where user_id = (select id from auth.users where name = 'Cy Fox')`))
  await comeBack(page, () => page.getByText('This page does not exist, or you may not see it').count()).toBe(1)
  expect(await page.locator('body').innerText()).not.toMatch(/ann@|Yellow Door/)
  await page.getByRole('link', { name: 'Go to the start' }).click()
  await page.getByText('You do not belong to a workspace').waitFor()
  expect(faults).toEqual([])
})

test.each([
  ['Invite', '/w/blue-door/settings/people', 'Invite people'],
  ['Delete', '/w/blue-door/settings/general', 'Delete workspace'],
  ['Leave', '/account/profile', 'Leave workspace Yellow Door'],
])('the dialog %s opens after its script did not arrive once', { timeout: 120_000 }, async (part, path, name) => {
  const { page } = await server.signIn('ann@example.com', path)
  const script = `**/assets/${part}-*.js`
  await page.route(script, route => route.abort())
  await button(page, name).click()
  await page.getByText('The program for this page did not arrive').waitFor()

  let arrive = () => {}
  await page.unroute(script)
  await page.route(script, async route => {
    await new Promise<void>(done => (arrive = done))
    await route.continue()
  })
  await button(page, 'Try again').click()
  await expect.poll(() => button(page, name).getAttribute('aria-busy'), patient).toBe('true')
  arrive()
  await page.getByRole('dialog').waitFor()
})
