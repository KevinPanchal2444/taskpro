import { afterAll, beforeAll, expect, test } from 'vitest'
import { button, longPerson, longWord, looking, type Looking } from './look'

let server: Looking
beforeAll(async () => {
  server = await looking()
  await server.setUp((await server.open()).page)
}, 60_000)
afterAll(() => server?.stop())

test('an import, from the empty page to its end', { timeout: 150_000 }, async () => {
  const { page, faults } = await server.signIn('ann@example.com', '/w/blue-door')
  await server.lookAt(page, '/w/blue-door/settings/import', 'imports, none yet')
  const lines = [`${longWord},Assignee,State,Priority,Due,Labels`, ...Array.from({ length: 12 }, (_, n) => `${longWord} ${n},${n % 2 ? longPerson : longWord},${n % 3 ? longWord : 'Done'},${longWord} ${n % 2},1/2/2027,"${longWord},b"`), ',,,,,']
  await page.locator('input[type=file]').setInputFiles({ name: `${longWord}.csv`, mimeType: 'text/csv', buffer: Buffer.from(lines.join('\n')) })
  await page.waitForURL('**/settings/import/*')
  await page.locator('[data-first-rows]').waitFor()
  await page.getByLabel(longWord, { exact: true }).first().selectOption({ label: 'Title' })
  await page.getByLabel('State', { exact: true }).selectOption({ label: 'Status' })
  await page.locator('[data-part]').filter({ hasText: 'Statuses' }).waitFor()
  await server.look(page, 'an import with everything to choose')
  await button(page, 'Check first').click()
  await page.locator('[data-import=ready]').waitFor()
  await page.locator('[data-problems]').waitFor()
  await server.look(page, 'an import after the check')
  await button(page, /^Import \d+ tasks$/).click()
  await page.locator('[data-import=finished]').waitFor()
  await server.look(page, 'an import that has ended')
  await server.ask(`with changed as (update imports set state = 'running', is_trial = false, total = 5000, done = 1234, beat_at = now() returning 1) select count(*)::text from changed`)
  await page.reload()
  await page.locator('[data-import=running]').waitFor()
  await server.look(page, 'an import that runs')
  await server.lookAt(page, '/w/blue-door/settings/import', 'imports')
  expect(faults).toEqual([])
  server.nothingWrong(5)
})
