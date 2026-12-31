import { afterAll, beforeAll, expect, test } from 'vitest'
import { filled, type Filled } from './filled'
import { pretendJira, token } from './jira'

let server: Filled
let jira: Awaited<ReturnType<typeof pretendJira>>
beforeAll(async () => void ([server, jira] = await Promise.all([filled(), pretendJira()])), 300_000)
afterAll(async () => {
  jira?.stop()
  await server?.stop()
}, 60_000)

test('projects come over from Jira with their keys', { timeout: 170_000 }, async () => {
  const ann = await server.signIn('ann@example.com', '/w/blue-door/settings/import')
  const { page } = ann
  await ann.button('From Jira')
  await page.waitForURL('**/settings/import/*')
  await ann.field('Address of Jira', jira.address)
  await ann.field('Personal access token', 'wrong')
  await ann.button('Connect')
  await ann.sees('Jira does not take the token.')
  await ann.button('Another address or token')
  await ann.field('Personal access token', token)
  await ann.button('Connect')
  await ann.to(page.getByLabel('Operations (OPS)'))
  await ann.press('Space')
  await ann.button('Look at these projects')
  await ann.sees('Statuses of OPS')
  const into = (name: string) => page.getByLabel(name, { exact: true }).locator('option:checked').innerText()
  expect([await into('Waiting for review'), await into("Won't Do"), await into('Blocker'), await into('Budget')]).toEqual(['In progress', 'Cancelled', 'Urgent', 'A new extra field'])
  await ann.sees('What happened to an issue before today. Its dates come over.')
  await ann.button('Check first')
  await ann.sees('6 new tasks')
  await ann.sees('Only some can see this in Jira.')
  await ann.sees('A comment by Carl Gone that only some can see in Jira is left out.')
  expect(await into('bray')).toBe('Bob Ray')
  await ann.button('Import 6 tasks')
  await page.locator('[data-import=finished]').waitFor()
  await ann.sees('Personal access token') // it was forgotten
  await ann.link('Open Operations')
  await ann.sees('Order the seals')
  await page.goto('/w/blue-door/t/OPS-2')
  await ann.sees('Carl Gone')
  await page.locator('[data-text] strong').filter({ hasText: 'bold' }).waitFor()
  await page.locator('[data-text] a[href="https://x.test/list"]').waitFor()
  await ann.sees('@Bob Ray')
  expect(ann.faults).toEqual([])
})
