import { afterAll, beforeAll, expect, test } from 'vitest'
import { person } from './keyboard'
import { start } from './server'

let server: Awaited<ReturnType<typeof start>>
beforeAll(async () => void (server = await start('without mail')), 300_000)
afterAll(() => server?.stop())

test('without a mail server the copied link of an invitation is enough, with the keyboard alone', { timeout: 120_000 }, async () => {
  const ann = await person(server.browser, server.address)
  await ann.page.goto(`/setup#${server.setup}`)
  await ann.field('Your name', 'Ann Lee')
  await ann.field('Mail address', 'ann@example.com')
  await ann.field('Password', 'seven quiet harbours')
  await ann.press('Enter')
  await ann.field('Name of the workspace', 'Blue Door')
  await ann.press('Enter')
  await ann.page.waitForURL('**/w/blue-door')

  await ann.link('People')
  await ann.button('Invite people')
  await ann.field('Mail addresses', 'ann@example.com, bob@example.com')
  await ann.button('Send invitation')
  // Whoever got no invitation stands beside those who got one.
  await ann.sees('ann@example.com belongs to the workspace already.')
  const field = ann.page.getByLabel('Link for bob@example.com', { exact: true })
  await ann.to(field)
  const link = new URL(await field.inputValue())

  const bob = await person(server.browser, server.address)
  await bob.page.goto(link.pathname + link.hash)
  await bob.sees('Ann Lee invites you to work in Blue Door as a member.')
  await bob.field('Your name', 'Bob Ray')
  await bob.field('Password', 'nine loud lighthouses')
  await bob.press('Enter')
  await bob.page.waitForURL('**/w/blue-door')

  await ann.page.reload()
  await ann.sees('Bob Ray')
  expect(
    await server.ask(
      `select string_agg(concat_ws(' ', u.name, u.email, m.role), ', ' order by u.name) from workspace_members m join auth.users u on u.id = m.user_id`,
    ),
  ).toBe('Ann Lee ann@example.com owner, Bob Ray bob@example.com member')
  expect(await server.ask(`select count(*)::text from invitations where accepted_at is null`)).toBe('0')
  expect([ann.faults, bob.faults]).toEqual([[], []])
})
