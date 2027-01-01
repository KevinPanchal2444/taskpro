import type axe from 'axe-core'
import { afterAll, beforeAll, expect, test } from 'vitest'
import { button, count, focus, longWord, looking, password, type Looking } from './look'

let server: Looking
beforeAll(async () => void (server = await looking()), 300_000)
afterAll(() => server?.stop())

test('an API token is made, used by a script, and revoked', { timeout: 240_000 }, async () => {
  const { page } = await server.open()
  await server.setUp(page)
  await page.goto('/account/security')
  await server.look(page, 'security without API tokens')
  await button(page, 'New API token').click()
  const dialog = page.getByRole('dialog')
  await server.look(page, 'a new API token')
  await button(page, 'Make token').click()
  await page.getByText('Please give it a name').waitFor()
  await dialog.getByLabel('Name').fill('Nightly report')
  await dialog.getByLabel('It may').selectOption('write')
  // Somebody else could sit here later, so the password is asked for again.
  await server.ask(count("update auth.sessions set confirmed_at = now() - interval '1 hour'"))
  await button(page, 'Make token').click()
  const again = page.getByRole('dialog').getByLabel('Password', { exact: true })
  await again.fill(password)
  await again.press('Enter')
  await page.getByText('It is never shown again.').waitFor()
  await focus(page).toMatch(/^P Copy the token now/)
  await server.look(page, 'the new API token')
  const token = await dialog.getByLabel('API token', { exact: true }).inputValue()
  const workspace = await dialog.getByLabel('Id of the workspace').inputValue()
  await button(page, 'Done').click()
  await expect.poll(() => page.evaluate(() => document.activeElement?.textContent)).toBe('New API token')
  await page.getByText('read and change tasks, comments, files, labels and views. It works until').waitFor()
  await page.getByText('Not used yet.').waitFor()
  expect(await page.content()).not.toContain(token)

  const { page: other } = await server.open() // without the cookie of the person
  await other.goto('/sign-in')
  const script = (path: string) =>
    other.evaluate(
      async ([path, token]) => {
        const answer = await fetch(path!, { headers: { Authorization: `Bearer ${token}` } })
        return [answer.status, (await answer.json()) as { name?: string; code?: string }] as const
      },
      [path, token],
    )
  expect((await script(`/api/v1/workspaces/${workspace}`))[0]).toBe(200)
  expect((await script('/api/v1/me'))[1].code).toBe('forbidden')

  await server.ask(count(`update auth.api_tokens set name = '${longWord}'`))
  await page.reload()
  await page.getByText('Last used on').waitFor()
  await page.getByText('API token made').waitFor()
  await server.look(page, 'security with an API token')
  await page.goto('/w/blue-door/settings/general')
  await page.getByLabel('Members may use API tokens').uncheck()
  await button(page, 'Save workspace').click()
  await page.getByText('Workspace saved').waitFor()
  expect((await script(`/api/v1/workspaces/${workspace}`))[0]).toBe(200) // an owner always may

  await page.goto('/account/security')
  await button(page, `Revoke the API token ${longWord}`).click()
  await server.look(page, 'revoking an API token')
  // The list comes late, so the focus must not go to the row that is about to disappear.
  await page.route(/\/me\/tokens$/, route => setTimeout(() => void route.continue(), 800))
  await dialog.getByRole('button', { name: 'Revoke' }).click()
  await page.getByText(`API token “${longWord}” revoked`).waitFor()
  await expect.poll(() => page.evaluate(() => document.activeElement?.textContent)).toBe('New API token')
  expect((await script(`/api/v1/workspaces/${workspace}`))[1].code).toBe('not_signed_in')
})

test('the description for people who write scripts can be read by everybody', { timeout: 120_000 }, async () => {
  const { page } = await server.open()
  await page.goto('/api/docs')
  await page.getByRole('heading', { name: 'Taskpro for programs' }).waitFor()
  for (const colorScheme of ['light', 'dark'] as const) {
    await page.emulateMedia({ colorScheme })
    for (const width of [1280, 320]) {
      await page.setViewportSize({ width, height: 800 })
      const found = await page.evaluate(async () => {
        const { violations } = await (window as unknown as { axe: typeof axe }).axe.run(document)
        return violations.map(v => `${v.id}: ${v.nodes[0]?.html}`)
      })
      expect(found, `${colorScheme}, ${width} px`).toEqual([])
      expect(await page.evaluate(() => document.documentElement.scrollWidth - innerWidth), `${width} px wide`).toBeLessThanOrEqual(0)
    }
  }
  await page.getByRole('link', { name: 'Tasks', exact: true }).click()
  await page.getByRole('heading', { name: 'POST /tasks', exact: true }).waitFor()
})
