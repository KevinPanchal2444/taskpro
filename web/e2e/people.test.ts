import { afterAll, beforeAll, expect, test } from 'vitest'
import { person } from './keyboard'
import { start } from './server'

let server: Awaited<ReturnType<typeof start>>
beforeAll(async () => void (server = await start()), 300_000)
afterAll(() => server?.stop())

const [first, second] = ['seven quiet harbours', 'nine loud lighthouses']
const roles = `select string_agg(u.name || ' ' || m.role, ', ' order by u.name) from workspace_members m join auth.users u on u.id = m.user_id`
const sessionsOf = (name: string) =>
  `select count(*)::text from auth.sessions s join auth.users u on u.id = s.user_id where u.name = '${name}' and s.ended_at is null`
const change = (what: string, name: string) =>
  `with changed as (update auth.sessions s set ${what} from auth.users u where u.id = s.user_id and u.name = '${name}' returning 1) select count(*)::text from changed`

test('from the set-up to signing out elsewhere, with the keyboard alone and 320 px wide', { timeout: 180_000 }, async () => {
  const ann = await person(server.browser, server.address)
  await ann.page.goto(`/setup#${server.setup}`)
  await ann.field('Your name', 'Ann Lee')
  // The secret is gone from the address, and nothing keeps it.
  expect(await ann.page.evaluate(() => [location.href, document.title, JSON.stringify([history.state, { ...localStorage }, { ...sessionStorage }])].join())).not.toContain(
    server.setup,
  )
  await ann.field('Mail address', 'ann@example.com')
  await ann.field('Password', first)
  await ann.press('Enter')
  await ann.field('Name of the workspace', 'Blue Door')
  await ann.press('Enter')
  await ann.arrives('**/w/blue-door')

  await ann.link('People')
  await ann.button('Invite people')
  await ann.field('Mail addresses', 'bob@example.com')
  await ann.button('Send invitation')
  await ann.sees('Invitation sent to bob@example.com')

  const bob = await person(server.browser, server.address)
  await bob.page.goto((await server.mail()).path)
  await bob.sees('Ann Lee invites you to work in Blue Door as a member.')
  expect(bob.page.url()).toBe(`${server.address}/invite`)
  await bob.field('Your name', 'Bob Ray')
  await bob.field('Password', first)
  await bob.press('Enter')
  await bob.arrives('**/w/blue-door')
  expect(await server.ask(roles)).toBe('Ann Lee owner, Bob Ray member')

  // Ann's page hears of him by itself.
  await ann.page.getByRole('button', { name: 'Change Bob Ray' }).waitFor({ timeout: 2_000 })
  await ann.button('Change Bob Ray')
  await ann.to(ann.page.getByRole('menuitem', { name: 'Make admin' }), 'ArrowDown')
  await ann.press('Enter')
  await ann.sees('Bob Ray is an admin now')
  expect(await server.ask(roles)).toBe('Ann Lee owner, Bob Ray admin')

  // Bob signs in on another device, and lands on the page that he wanted.
  const elsewhere = await person(server.browser, server.address)
  await elsewhere.page.goto('/account/sessions')
  await elsewhere.field('Mail address', 'bob@example.com')
  await elsewhere.field('Password', first)
  await elsewhere.press('Enter')
  await elsewhere.arrives('**/account/sessions')
  expect(await server.ask(sessionsOf('Bob Ray'))).toBe('2')
  await elsewhere.link('Profile')
  await elsewhere.field('Your name', 'Robert Ray')

  await bob.page.goto('/account/sessions')
  await bob.button('Sign out everywhere else')
  await bob.sees('You are signed in only here.')
  expect(await server.ask(sessionsOf('Bob Ray'))).toBe('1')

  // A new password always needs the present one, however short ago he signed in.
  await bob.link('Security')
  await bob.field('Current password', second)
  await bob.field('New password', second)
  await bob.press('Enter')
  await bob.sees('This is not your password')
  await bob.field('Current password', first)
  await bob.press('Enter')
  await bob.sees('Password changed. You are signed out everywhere else')

  await ann.button('Change Bob Ray')
  await ann.to(ann.page.getByRole('menuitem', { name: 'Remove from workspace' }), 'ArrowDown')
  await ann.press('Enter')
  await ann.button('Keep Bob Ray')

  // On the other device the page and what was typed are still there. Only the new password lets it go on.
  await elsewhere.press('Enter')
  await elsewhere.sees('You were signed out')
  await elsewhere.field('Password', first)
  await elsewhere.press('Enter')
  await elsewhere.sees(/password.*wrong|wrong.*password/i)
  await elsewhere.field('Password', second)
  await elsewhere.press('Enter')
  await elsewhere.sees('Profile saved')
  expect(await server.ask(`select name from auth.users where email = 'bob@example.com'`)).toBe('Robert Ray')

  // Signing out leaves nothing of the person behind, not even with the way back.
  await elsewhere.button('Account and appearance')
  await elsewhere.button('Sign out')
  await elsewhere.arrives('**/sign-in')
  await elsewhere.sees('Forgot your password?') // The address alone is there before the server has answered.
  await elsewhere.page.goBack()
  await elsewhere.arrives('**/sign-in*')
  expect(await elsewhere.page.getByText('Robert').count()).toBe(0)

  expect([ann.faults, bob.faults, elsewhere.faults]).toEqual([[], [], []])
})

test('a new password and a new address by mailed links', { timeout: 120_000 }, async () => {
  const ann = await person(server.browser, server.address)
  const askFor = async (address: string) => {
    await ann.page.goto('/forgot-password')
    await ann.field('Mail address', address)
    await ann.press('Enter')
    await ann.sees(address)
    return (await ann.page.getByRole('main').innerText()).replace(address, '')
  }
  expect(await askFor('nobody@example.com')).toBe(await askFor('ann@example.com'))

  const reset = await server.mail() // The first mail, so there was none for the other address.
  expect(reset.text).toContain('ann@example.com')
  await ann.page.goto(reset.path)
  await ann.field('New password', second)
  await ann.press('Enter')
  await ann.link('Sign in')
  await ann.field('Mail address', 'ann@example.com')
  await ann.field('Password', second)
  await ann.press('Enter')
  await ann.arrives('**/w/blue-door')

  // More than ten minutes later the password is asked for once more, and then the change goes on by itself, with a new token.
  await ann.page.goto('/account')
  expect(await server.ask(change("confirmed_at = now() - interval '11 minutes'", 'Ann Lee'))).not.toBe('0')
  const tokenOf = async () => (await ann.page.context().cookies())[0]!.value
  const old = await tokenOf()
  await ann.field('New address', 'lee@example.com')
  await ann.press('Enter')
  await ann.sees('Confirm that it is you')
  await ann.field('Password', second)
  await ann.press('Enter')
  await ann.sees('A mail is on its way to lee@example.com')
  expect(await tokenOf()).not.toBe(old)
  const mails = [await server.mail(), await server.mail()]
  await ann.page.goto(mails.find(m => m.path.startsWith('/confirm-email'))!.path)
  await ann.button('Confirm this address')
  await ann.sees('Your account uses this address from now on')
  expect(await server.ask(`select email from auth.users where name = 'Ann Lee'`)).toBe('lee@example.com')
  expect(ann.faults).toEqual([])
})

test('whoever signs in as somebody else over a page gets a fresh one, and what the other typed is not sent', { timeout: 60_000 }, async () => {
  const page = await person(server.browser, server.address)
  await page.page.goto('/sign-in?to=/account/profile')
  await page.field('Mail address', 'lee@example.com')
  await page.field('Password', second)
  await page.press('Enter')
  await page.field('Your name', 'Only for Ann')
  expect(await server.ask(change('ended_at = now()', 'Ann Lee'))).not.toBe('0')
  await page.press('Enter')
  await page.sees('You were signed out')
  await page.field('Mail address', 'bob@example.com')
  await page.field('Password', second)
  await page.press('Enter')
  await page.arrives('**/w/blue-door')
  await page.page.goto('/account/profile')
  await page.sees('bob@example.com')
  expect(await server.ask(`select string_agg(name, ', ' order by name) from auth.users`)).toBe('Ann Lee, Robert Ray')
  expect(page.faults).toEqual([])
})

test('the page of one person does nothing for somebody who signed in in another tab', { timeout: 60_000 }, async () => {
  const ann = await person(server.browser, server.address)
  const signIn = async (address: string) => {
    await ann.field('Mail address', address)
    await ann.field('Password', second)
    await ann.press('Enter')
  }
  await ann.page.goto('/sign-in?to=/account/profile')
  await signIn('lee@example.com')
  await ann.field('Your name', 'Ann Lee-Ray')

  // Her session ends without a word to this tab, and in another one somebody else signs in.
  await ann.page.context().clearCookies()
  const tab = await ann.page.context().newPage()
  await tab.goto('/sign-in')
  await tab.getByLabel('Mail address').fill('bob@example.com')
  await tab.getByLabel('Password', { exact: true }).fill(second)
  await tab.getByLabel('Password', { exact: true }).press('Enter')
  await tab.waitForURL('**/w/blue-door')

  await ann.press('Enter')
  await ann.sees('You were signed out')
  const names = `select string_agg(name, ', ' order by name) from auth.users`
  expect(await server.ask(names)).toBe('Ann Lee, Robert Ray')
  await signIn('lee@example.com')
  await ann.sees('Profile saved')
  expect(await server.ask(names)).toBe('Ann Lee-Ray, Robert Ray')
  expect(ann.faults).toEqual([])
})

test('signing out leaves nothing behind, also without the server', { timeout: 60_000 }, async () => {
  const ann = await person(server.browser, server.address)
  // Whoever loses the connection at once does not have the scripts that come after the page.
  await ann.page.context().route('**/Again-*', route => route.abort())
  await ann.page.goto('/sign-in?to=/account/profile')
  await ann.field('Mail address', 'lee@example.com')
  await ann.field('Password', second)
  await ann.press('Enter')
  await ann.sees('You sign in with')

  // The dialog that asks for the password again comes as soon as its script does, and what is typed below it stays.
  await server.ask(`with old as (update auth.sessions set confirmed_at = now() - interval '1 hour' where ended_at is null returning 1) select count(*)::text from old`)
  await ann.field('New address', 'ann.lee@example.com')
  await ann.press('Enter')
  await ann.page.waitForTimeout(500)
  await ann.page.context().unroute('**/Again-*')
  await ann.sees('Confirm that it is you')
  await ann.press('Escape')
  expect(await ann.page.getByLabel('New address').inputValue()).toBe('ann.lee@example.com')

  await ann.page.context().route('**/Again-*', route => route.abort())
  await ann.page.reload()
  await ann.sees('You sign in with')
  await ann.link('Security') // so that the way back leads to a page of hers
  await ann.sees('What happened')
  const tab = await ann.page.context().newPage()
  await tab.goto('/account/profile')
  await tab.getByText('You sign in with').waitFor()
  const alive = await server.ask(sessionsOf('Ann Lee-Ray'))
  await ann.button('Account and appearance')
  await ann.page.context().setOffline(true)
  await ann.button('Sign out')

  // The page says that the server does not know of it, because the session is still alive.
  await ann.sees('The server did not confirm that you are signed out')
  await expect.poll(() => ann.page.evaluate(() => `${document.activeElement?.tagName} ${document.activeElement?.textContent}`)).toBe('H1 Sign out') // the button that had it is gone
  // Without the names of our scripts, which end with random letters, and those were "ANn" once.
  const left = (page = ann.page) =>
    page.evaluate(() => [location.href, document.title, document.documentElement.outerHTML.replace(/\/assets\/[\w-]+/g, ''), JSON.stringify([{ ...localStorage }, { ...sessionStorage }])].join())
  expect(await left()).not.toMatch(/Ann|lee@|blue-door|Blue Door/i)
  await tab.getByText('The server did not confirm that you are signed out').waitFor()
  expect(await left(tab)).not.toMatch(/Ann|lee@|blue-door|Blue Door/i)
  await ann.page.goBack()
  expect(await left()).not.toMatch(/Ann|lee@|Blue Door/i)
  expect(await server.ask(sessionsOf('Ann Lee-Ray'))).toBe(alive)

  await ann.page.context().setOffline(false)
  await ann.button('Try again')
  await ann.arrives('**/sign-in')
  await tab.waitForURL('**/sign-in')
  await ann.sees('Forgot your password?')
  expect(await server.ask(sessionsOf('Ann Lee-Ray'))).toBe(String(Number(alive) - 1))
  expect(await ann.page.context().cookies()).toEqual([])
  expect(ann.faults).toEqual([])
})
