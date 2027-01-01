import { createHmac } from 'node:crypto'
import type { Page } from 'playwright'
import { afterAll, beforeAll, expect, test } from 'vitest'
import { button, count, focus, looking, password, type Looking } from './look'

let server: Looking
beforeAll(async () => void (server = await looking()), 300_000)
afterAll(() => server?.stop())

/** What an authenticator app shows for this key, so many steps of 30 seconds from now. */
function codeOf(key: string, steps: number) {
  const bits = [...key.replaceAll(' ', '')].map(c => 'ABCDEFGHIJKLMNOPQRSTUVWXYZ234567'.indexOf(c).toString(2).padStart(5, '0')).join('')
  const counter = Buffer.alloc(8)
  counter.writeBigUInt64BE(BigInt(Math.floor(Date.now() / 30_000) + steps))
  const hash = createHmac('sha1', Buffer.from(bits.match(/.{8}/g)!.map(b => parseInt(b, 2)))).update(counter).digest()
  return String((hash.readUInt32BE(hash[19]! & 15) & 0x7fffffff) % 1_000_000).padStart(6, '0')
}
const keyOn = (page: Page) => page.locator('code').first().innerText()
const codesOn = (page: Page) => page.locator('li code').allInnerTexts()
/** As if the codes until now had not been used, because nobody wants to wait half a minute here. */
const later = () => server.ask(count('update auth.totp set last_counter = 0'))

test('switching the second step on, signing in with it, without the phone, and with a new one', { timeout: 240_000 }, async () => {
  const { page } = await server.open()
  await page.setViewportSize({ width: 1280, height: 720 })
  await server.setUp(page)
  await page.goto('/account/security')
  await button(page, 'Set up second step').click()
  await page.getByRole('img', { name: 'QR code for your authenticator app.' }).waitFor()
  await server.look(page, 'second step, the set-up')
  const field = (name: string) => page.getByRole('dialog').getByLabel(name, { exact: true })
  await field('Code that the app shows now').fill('12')
  await button(page, 'Switch on').click()
  await page.getByText('This code is not right').waitFor()
  await field('Code that the app shows now').fill(codeOf(await keyOn(page), 0))
  await button(page, 'Switch on').click()
  await page.getByText('Keep these recovery codes').waitFor()
  const codes = await codesOn(page)
  expect(codes).toHaveLength(10)
  await server.look(page, 'second step, the recovery codes')
  await page.emulateMedia({ media: 'print' })
  // Back and again, and a look in the same moment: nothing may need time to go from the paper.
  const atOnce = await page.locator('main h1').evaluate(e => {
    const codes = document.querySelector('[data-print-alone]')!
    codes.removeAttribute('data-print-alone')
    const without = getComputedStyle(e).visibility
    codes.setAttribute('data-print-alone', '')
    return [without, getComputedStyle(e).visibility]
  })
  expect(atOnce).toEqual(['visible', 'hidden'])
  expect(await page.getByText(codes[9]!).evaluate(e => getComputedStyle(e).visibility)).toBe('visible')
  await page.emulateMedia({ media: null })
  const file = page.waitForEvent('download')
  await button(page, 'Download').click()
  expect((await file).suggestedFilename()).toBe('recovery-codes.txt')
  await field('Enter one of them').fill('abcd')
  await button(page, 'I have kept them').click()
  await page.getByText('This is none of the codes above').waitFor()
  await field('Enter one of them').fill(codes[3]!.toUpperCase())
  await button(page, 'I have kept them').click()
  await page.getByText('The second step is on').waitFor()
  await page.getByText('You have 10 recovery codes left.').waitFor()
  await server.look(page, 'security with a second step')

  // The old app let everybody in who had the password, without a question for the code.
  const { page: other } = await server.open()
  const enter = async (to: string) => {
    await other.goto(`/sign-in?to=${to}`)
    await other.getByLabel('Mail address').fill('ann@example.com')
    await other.getByLabel('Password', { exact: true }).fill(password)
    await other.keyboard.press('Enter')
  }
  await enter('/account/security')
  await other.getByText('Enter the code that your authenticator app shows.').waitFor()
  await expect.poll(() => other.evaluate(() => document.activeElement?.getAttribute('autocomplete'))).toBe('one-time-code')
  await server.look(other, 'sign-in, the code')
  const beside = await other.context().newPage()
  await beside.goto('/w/blue-door')
  await beside.getByRole('heading', { name: 'Sign in' }).waitFor()
  await beside.close()
  await other.getByLabel('Code', { exact: true }).fill('123')
  await other.keyboard.press('Enter')
  await other.getByText('This code is not right').waitFor()
  await later()
  expect(await page.locator('code').count()).toBe(0) // the key and the codes are shown nowhere any more
  await button(other, 'Use a recovery code').click()
  await other.getByLabel('Recovery code').fill(codes[0]!)
  await server.look(other, 'sign-in, a recovery code')
  await other.getByLabel('Recovery code').press('Enter')
  await other.waitForURL('**/account/security')
  await other.getByText('You have 9 recovery codes left.').waitFor()

  // A new phone: off, and on again.
  await button(other, 'Switch off').click()
  await server.look(other, 'switching the second step off')
  await other.getByRole('dialog').getByRole('button', { name: 'Switch off' }).click()
  await other.getByText('Your password alone is enough to sign in.').waitFor()

  // The server demands it from everybody.
  await server.ask(count('update auth.instance_settings set totp_required = true'))
  await server.ask(count('update auth.sessions set ended_at = now() where ended_at is null'))
  await enter('/w/blue-door')
  await other.getByText('This server asks everybody for a second step.').waitFor()
  await server.look(other, 'sign-in, the set-up that is demanded')
  const newKey = await keyOn(other)
  await other.getByLabel('Code that the app shows now').fill(codeOf(newKey, 0))
  await button(other, 'Switch on').click()
  await other.getByText('Keep these recovery codes').waitFor()
  await focus(other).toMatch(/^P Keep these recovery codes/)
  await other.getByLabel('Enter one of them').fill((await codesOn(other))[9]!)
  await button(other, 'I have kept them').click()
  await other.waitForURL('**/w/blue-door')

  // The session ends while somebody is at work, and after five wrong codes the password is asked for again.
  await server.ask(count('update auth.sessions set ended_at = now() where ended_at is null'))
  await later()
  await enter('/w/blue-door')
  for (let wrong = 0; wrong < 5; wrong++) {
    await other.getByLabel('Code', { exact: true }).fill(`00${wrong}`)
    await other.keyboard.press('Enter')
    if (wrong < 4) await other.getByText('This code is not right').waitFor()
    if (wrong < 4) await expect.poll(() => server.ask(`select hits::text from auth.throttles where key like 'codes:%'`)).toBe(String(wrong + 1))
  }
  await other.getByText('There were too many wrong codes. Please begin again with your password').waitFor()
  await server.look(other, 'sign-in after too many wrong codes')
  await server.ask(count('delete from auth.throttles'))
  await other.getByLabel('Password', { exact: true }).fill(password)
  await other.keyboard.press('Enter')
  await other.getByLabel('Code', { exact: true }).fill(codeOf(newKey, 0))
  await other.keyboard.press('Enter')
  await other.waitForURL('**/w/blue-door')
  server.nothingWrong(7)
})
