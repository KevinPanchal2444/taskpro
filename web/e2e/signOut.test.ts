import type { Page } from 'playwright'
import { afterAll, beforeAll, expect, test } from 'vitest'
import { filled, password, type Filled } from './filled'
import { patient } from './look'

let server: Filled
beforeAll(async () => {
  server = await filled()
  await server.project('OPS', 12)
  await server.put(`update tasks set description = 'Old text' where number = 7`)
}, 120_000)
afterAll(() => server?.stop())

const isTimed = { timeout: 60_000 }
const at = '/w/blue-door/t/OPS-1'
const menu = (page: Page) => page.getByRole('button', { name: /Ann Lee/ }).first().click()
const action = (page: Page) => page.getByRole('button', { name: 'Sign out', exact: true })
const signOut = async (page: Page) => {
  await menu(page)
  await action(page).click()
}
const isOut = (page: Page) => page.getByText('Forgot your password?').waitFor()
const isRefused = (page: Page, timeout = 10_000) => page.getByText('The server did not confirm that you are signed out').waitFor({ timeout })
const kept = (page: Page) => page.evaluate(() => JSON.stringify({ ...localStorage }))

async function write(page: Page, key: string, text: string, button = 'Add a description') {
  await page.goto(`/w/blue-door/t/${key}`)
  await page.getByRole('button', { name: button, exact: true }).click()
  await expect.poll(() => page.getByRole('textbox', { name: 'Description', exact: true }).getAttribute('contenteditable')).toBe('true')
  await page.keyboard.type(text)
}

for (const how of ['without the network', 'when the server has a new version'] as const)
  test(`the way to "Sign out" is there ${how}, also if nobody has opened it before`, isTimed, async () => {
    const { page } = await server.signIn('ann@example.com', at)
    await expect.poll(() => page.evaluate(() => performance.getEntriesByType('resource').some(r => r.name.includes('/Panel-'))), patient).toBe(true)
    if (how === 'without the network') await page.context().setOffline(true)
    else await page.context().route('**/assets/*.js', r => r.fulfill({ status: 404, body: '' }))
    await menu(page)
    await action(page).waitFor()
  })

test('a text written between a sign-out without an answer and "Try again" goes too, and so does what a second tab writes', isTimed, async () => {
  const { page } = await server.signIn('ann@example.com', at)
  const open = await page.context().newPage()
  await write(open, 'OPS-1', 'SECRET one')
  await page.context().route('**/auth/sign-out', r => r.abort())
  await page.bringToFront()
  await signOut(page)
  await isRefused(page)
  await isRefused(open)
  const other = await page.context().newPage()
  await write(other, 'OPS-2', 'SECRET two')
  await expect.poll(() => kept(other)).toContain('SECRET two')
  await other.close()
  await page.context().unroute('**/auth/sign-out')
  await page.getByRole('button', { name: 'Try again' }).click()
  await isOut(page)
  await isOut(open)
  expect(await kept(page)).not.toMatch(/SECRET|draft/)
})

test('a tab that is still loading while somebody signs out does not show them', isTimed, async () => {
  const { page } = await server.signIn('ann@example.com', at)
  const other = await page.context().newPage()
  let go = () => {}
  const held = new Promise<void>(done => (go = done))
  const isAsked = new Promise<void>(asked =>
    other.route('**/api/v1/me', async r => {
      const response = await r.fetch()
      asked()
      await held
      await r.fulfill({ response })
    }),
  )
  await other.goto('/account/profile')
  await isAsked
  await signOut(page)
  await isOut(page)
  go()
  await isOut(other)
})

test('a page whose scripts come only after somebody has signed out does not show them', isTimed, async () => {
  const { page } = await server.signIn('ann@example.com', at)
  const other = await page.context().newPage()
  let go = () => {}
  const held = new Promise<void>(done => (go = done))
  await other.route('**/assets/*.js', async r => (await held, r.continue()))
  // The server names this question in a header, so it is answered before any script runs. Not every browser does that.
  const early = Promise.race([other.waitForResponse('**/api/v1/me'), page.waitForTimeout(3000)])
  await other.goto(at, { waitUntil: 'commit' })
  await early
  await signOut(page)
  await isOut(page)
  go()
  await isOut(other)
})

test('the page says so when the server never answers', isTimed, async () => {
  const { page } = await server.signIn('ann@example.com', at)
  await page.context().route('**/auth/sign-out', () => {})
  await signOut(page)
  await isRefused(page, 30_000)
})

test('nothing of the person stays in the browser, and the next one has favourites of their own', isTimed, async () => {
  const { page } = await server.signIn('ann@example.com', '/w/blue-door/projects')
  const star = page.getByRole('button', { name: /favourite/i }).first()
  await star.click()
  await expect.poll(() => star.getAttribute('aria-pressed')).toBe('true')
  await page.reload()
  await expect.poll(() => star.getAttribute('aria-pressed')).toBe('true')
  await page.goto('/w/blue-door/p/OPS?layout=list')
  await page.getByText('Task 1', { exact: true }).first().waitFor()
  await signOut(page)
  await isOut(page)
  expect(await kept(page)).toMatch(/^\{"taskpro-left":"\d+"\}$/) // only when, not who
})

test('the favourites of somebody whose session has ended are not those of the next one', isTimed, async () => {
  const { page } = await server.signIn('ann@example.com', '/w/blue-door/projects')
  const star = page.getByRole('button', { name: /favourite/i }).first()
  await star.click()
  await page.context().clearCookies()
  await page.goto('/sign-in?to=/w/blue-door/projects')
  await page.getByLabel('Mail address').fill('bob@example.com')
  await page.getByLabel('Password', { exact: true }).fill(password)
  await page.keyboard.press('Enter')
  await star.waitFor()
  expect(await star.getAttribute('aria-pressed')).toBe('false')
})

for (const [key, button] of [['OPS-9', 'Add a description'], ['OPS-7', 'Edit']] as const)
  test(`leaving the task right after the last key keeps the whole text (${button})`, isTimed, async () => {
    const { page } = await server.signIn('ann@example.com', at)
    await write(page, key, 'A long text of an hour.', button)
    await expect.poll(() => kept(page)).toContain('A long text of an hour.')
    await page.keyboard.type(' x')
    await page.evaluate(() => document.querySelector<HTMLElement>('[data-task] nav a')!.click())
    await page.waitForURL('**/p/OPS**')
    await expect.poll(() => kept(page)).toContain('A long text of an hour. x')
  })

test('another tab does not wait for ever when the one that signs out is closed', { timeout: 90_000 }, async () => {
  const { page } = await server.signIn('ann@example.com', at)
  const other = await page.context().newPage()
  await other.goto(at)
  await other.locator('main h1').waitFor()
  await page.context().route('**/auth/sign-out', () => {})
  await page.bringToFront()
  await signOut(page)
  await other.getByRole('heading', { name: 'Sign out' }).waitFor()
  await page.close()
  await isRefused(other, 45_000)
})
