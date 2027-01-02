import { afterAll, beforeAll, expect, test } from 'vitest'
import { button, count, longPerson, longPlace, looking, password, type Looking } from './look'

let server: Looking
beforeAll(async () => void (server = await looking()), 300_000)
afterAll(() => server?.stop())

/** Who signs in at the provider from now on. Gives its address. */
const provider = (who: Record<string, unknown>) => server.ask(`provider ${JSON.stringify({ email_verified: true, ...who })}`)
const members = `select string_agg(u.email || ' ' || m.role, ', ' order by u.email) from workspace_members m join auth.users u on u.id = m.user_id`

test('an administrator connects a provider, and somebody signs in with it, confirms with it and comes back with it', { timeout: 240_000 }, async () => {
  const issuer = await provider({ sub: '7', email: 'eve@example.com', name: 'Eve Ash' })
  const { page } = await server.open()
  await server.setUp(page)

  await page.setViewportSize({ width: 1280, height: 720 })
  await button(page, `${longPerson}, your account`).click()
  await page.getByRole('link', { name: 'Administration' }).click()
  await page.getByRole('link', { name: 'Sign-in' }).click()
  await page.getByText('People sign in with a password.').waitFor()
  await server.look(page, 'administration, no provider')
  await button(page, 'Add provider').click()
  const field = (name: string) => page.getByRole('dialog').getByLabel(name, { exact: true })
  expect(await field('Address to enter at the provider').inputValue()).toBe(`${server.address}/api/v1/auth/oidc/callback`)
  await field('Name').fill('Entra ID')
  await field('Address of the provider').fill('https://login.microsoftonline.com/common/v2.0')
  await field('Client ID').fill('taskpro')
  await field('Client secret').fill('wrong')
  await field('Domains of your mail addresses').fill('example.com, second.example')
  await field('Make an account for people who have none').check()
  await field('Workspace for new accounts').selectOption({ label: longPlace })
  await page.getByRole('dialog').getByRole('button', { name: 'Add provider' }).click()
  await page.getByText('people of every organisation in the world could sign in').waitFor()
  await server.look(page, 'administration, new provider with a fault')
  await field('Address of the provider').fill(issuer)
  await page.getByRole('dialog').getByRole('button', { name: 'Add provider' }).click()
  await page.getByText('Entra ID is added and still switched off.').waitFor()

  const menu = async (entry: string) => {
    await button(page, 'Actions for Entra ID').click()
    await page.getByRole('menuitem', { name: entry }).click()
  }
  await menu('Try it')
  await page.getByText('Client ID and secret: needs a change').waitFor()
  await server.look(page, 'administration, a provider with a wrong secret')
  await button(page, 'Close').click()
  await menu('Change')
  await field('Client secret').fill('a secret of the provider')
  await button(page, 'Save provider').click()
  await page.getByText('Entra ID is saved').waitFor()
  await menu('Try it')
  await page.getByText('Everything that can be tried without a sign-in is in order.').waitFor()
  await button(page, 'Close').click()
  await menu('Switch on')
  await page.getByText('On, nobody has used it yet').waitFor()
  await server.look(page, 'administration, a provider')

  // Eve has no account. The provider makes her one, and she lands on the page that she wanted.
  const { page: eve } = await server.open()
  await eve.goto('/w/blue-door/settings/people')
  await button(eve, 'Sign in with Entra ID').waitFor()
  await server.look(eve, 'sign-in with a provider')
  await button(eve, 'Sign in with Entra ID').click()
  await eve.waitForURL('**/w/blue-door/settings/people')
  expect(await server.ask(members)).toBe('ann@example.com owner, eve@example.com member')

  // Without a password she confirms with the provider, in another tab. What she typed stays.
  await server.ask(count(`update auth.sessions set confirmed_at = now() - interval '1 hour' where through_sso`))
  await eve.goto('/account/profile')
  await eve.getByLabel('New address').fill('eve.ash@example.com')
  await button(eve, 'Change address').click()
  await eve.getByText('Sign in once more with your organisation').waitFor()
  await server.look(eve, 'confirming with a provider')
  const beside = eve.waitForEvent('popup')
  await button(eve, 'Confirm with Entra ID').click()
  await beside
  await eve.getByRole('dialog').waitFor({ state: 'hidden' })
  await expect.poll(() => server.ask(`select count(*)::text from auth.email_tokens where purpose = 'change_email'`)).toBe('1')

  // Her session ends while she types. She signs in again beside the page.
  await server.ask(count(`update auth.sessions set ended_at = now() where through_sso and ended_at is null`))
  await eve.getByLabel('Your name').fill('Eve Birch')
  await button(eve, 'Save profile').click()
  await eve.getByText('You were signed out').waitFor()
  await server.look(eve, 'signing in again with a provider')
  const again = eve.waitForEvent('popup')
  await button(eve, 'Sign in with Entra ID').click()
  await again
  await eve.getByRole('dialog').waitFor({ state: 'hidden' })
  await expect.poll(() => server.ask(`select name from auth.users where email = 'eve@example.com'`)).toBe('Eve Birch')

  await eve.goto('/account/security')
  await eve.getByText('You sign in with your organisation, so this account has no password.').waitFor()
  await server.look(eve, 'security of an account with a provider')
  await button(eve, 'Disconnect Entra ID').click()
  await eve.getByText('This is the only way to sign in to your account.').waitFor()

  // Ann looks after the server, so only she herself can connect her account.
  await provider({ sub: '1', email: 'ann@example.com' })
  const { page: ann } = await server.open()
  await ann.goto('/sign-in')
  await button(ann, 'Sign in with Entra ID').click()
  await ann.getByText('No account here belongs to this sign-in.').waitFor()
  await server.look(ann, 'sign-in that was refused')
  await page.goto('/account/security')
  await button(page, 'Connect Entra ID').click()
  await button(page, 'Disconnect Entra ID').waitFor()
  await button(ann, 'Sign in with Entra ID').click()
  await ann.waitForURL('**/w/blue-door')

  // The provider is down, and passwords are for administrators only.
  await server.ask('provider down')
  await server.ask(count('update auth.instance_settings set password_sign_in = false'))
  const { page: late } = await server.open()
  await late.goto('/sign-in')
  await button(late, 'Sign in with Entra ID').click()
  await late.getByText('Entra ID does not answer as it should.').waitFor()
  await server.look(late, 'sign-in without the provider')
  await button(late, 'Sign in as administrator with a password').click()
  await late.getByLabel('Mail address').fill('ann@example.com')
  await late.getByLabel('Password', { exact: true }).fill(password)
  await late.keyboard.press('Enter')
  await late.waitForURL('**/w/blue-door')
  server.nothingWrong(9)
})
