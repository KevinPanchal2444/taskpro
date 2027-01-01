import { afterAll, beforeAll, expect, test } from 'vitest'
import { button, count, focus, looking, type Looking } from './look'
import { receiver } from './webhooks'

let server: Looking
let program: Awaited<ReturnType<typeof receiver>>
beforeAll(async () => void ([server, program] = await Promise.all([looking(), receiver()])), 300_000)
afterAll(() => {
  program?.stop()
  return server?.stop()
})

test('a webhook is added, tried, repaired and deleted', { timeout: 240_000 }, async () => {
  const { page } = await server.open()
  await server.setUp(page)
  await page.goto('/w/blue-door/settings/webhooks')
  await server.look(page, 'no webhooks')
  await button(page, 'New webhook').click()
  const dialog = page.getByRole('dialog')
  await server.look(page, 'a new webhook')
  await button(page, 'Add webhook').click()
  await page.getByText('Please enter the address of the program').waitFor()
  await dialog.getByLabel('Address').fill('ftp://example.com')
  await button(page, 'Add webhook').click()
  await page.getByText('This is not the address of a web server').waitFor()
  await dialog.getByLabel('Address').fill(program.address)
  await dialog.getByLabel('Tasks', { exact: true }).uncheck()
  await button(page, 'Add webhook').click()
  await page.getByText('Choose at least one kind of event').waitFor()
  await dialog.getByLabel('Tasks', { exact: true }).check()
  await dialog.getByLabel('Who joins and leaves the workspace').check()
  await button(page, 'Add webhook').click()
  await page.getByText('It is never shown again.').waitFor()
  await focus(page).toMatch(/^P Copy the secret now/)
  await server.look(page, 'the secret of a webhook')
  const secret = await dialog.getByLabel('Secret', { exact: true }).inputValue()
  await button(page, 'Done').click()
  await page.getByText('Switched on').waitFor()
  expect(await page.content()).not.toContain(secret)

  const menu = async (entry: string) => {
    await button(page, `What to do with the webhook ${program.address}`).click()
    await page.getByRole('menuitem', { name: entry }).click()
  }
  await menu('Send a test')
  await dialog.getByText('Arrived.').waitFor()
  expect(program.messages.map(m => [m.type, m.genuine(secret)])).toEqual([['webhook.tested', true]])
  await server.look(page, 'what was sent to a webhook')

  program.state.status = 500
  await dialog.getByRole('button', { name: 'Send webhook.tested again' }).click()
  await dialog.getByText('The program answered with the code 500.').waitFor()
  await dialog.getByText('1 attempt').or(dialog.getByText('2 attempts')).waitFor()
  await server.look(page, 'a message that did not arrive')
  await button(page, 'Close').click()
  await expect.poll(() => page.evaluate(() => document.activeElement?.getAttribute('aria-label'))).toBe(`What to do with the webhook ${program.address}`)
  program.state.status = 204

  await menu('New secret')
  await server.look(page, 'a new secret for a webhook')
  await button(page, 'Make a new secret').click()
  const next = await dialog.getByLabel('Secret', { exact: true }).inputValue()
  await button(page, 'Done').click()
  program.messages.length = 0
  await menu('Send a test')
  await expect.poll(() => program.messages.map(m => [m.genuine(secret), m.genuine(next)]), { timeout: 20_000 }).toEqual([[true, true]])
  await button(page, 'Close').click()

  // The box for tasks stands for many kinds. What a script chose more finely stays when somebody saves the dialog.
  await server.ask(count("update webhooks set event_kinds = '{task.created}'"))
  await page.reload()
  await menu('Change webhook')
  await dialog.getByLabel('Comments').check()
  await button(page, 'Save webhook').click()
  await page.getByText('saved').waitFor()
  expect(await server.ask("select string_agg(k, ' ' order by k) from webhooks, unnest(event_kinds) k")).toBe('comment.created comment.deleted comment.updated task.created')

  await menu('Switch off')
  await page.getByText('switched off', { exact: false }).first().waitFor()
  await page.getByText('Switched off', { exact: true }).waitFor()
  await server.look(page, 'a webhook that is switched off')
  await menu('Delete webhook')
  await server.look(page, 'deleting a webhook')
  // The list comes late, so the focus must not go to the row that is about to disappear.
  await page.route(/\/webhooks(\?|$)/, route => setTimeout(() => void route.continue(), 800))
  await dialog.getByRole('button', { name: 'Delete webhook' }).click()
  await page.getByText(/Webhook to .* deleted/).waitFor()
  await expect.poll(() => page.evaluate(() => document.activeElement?.textContent)).toBe('New webhook')
})

test('whoever manages a project has webhooks for it, and nobody else sees them', { timeout: 120_000 }, async () => {
  const { page } = await server.signIn('ann@example.com', '/w/blue-door')
  await page.evaluate(async () => {
    const me = (await (await fetch('/api/v1/me')).json()) as { workspaces: { id: string }[] }
    await fetch(`/api/v1/workspaces/${me.workspaces[0]!.id}/projects`, { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ key: 'OPS', name: 'Operations' }) })
  })
  await page.goto('/w/blue-door/p/OPS/settings/webhooks')
  await button(page, 'New webhook').click()
  const dialog = page.getByRole('dialog')
  expect(await dialog.getByLabel('Who joins and leaves the workspace').count()).toBe(0)
  await dialog.getByLabel('Address').fill(program.address)
  await button(page, 'Add webhook').click()
  await button(page, 'Done').click()
  await page.getByText('Switched on').waitFor()
  await server.look(page, 'the webhooks of a project')
  await page.goto('/w/blue-door/settings/webhooks')
  await page.getByText('It hears nothing of private projects').waitFor()
  expect(await page.getByText(program.address).count()).toBe(0) // it stands with its project

  await server.join('Tom', 'tom@example.com', { 'blue-door': 'member' })
  const { page: other } = await server.signIn('tom@example.com', '/w/blue-door')
  for (const place of ['/w/blue-door/settings/webhooks', '/w/blue-door/p/OPS/settings/webhooks']) {
    await other.goto(place)
    await other.getByRole('heading', { level: 1 }).waitFor()
    expect(await button(other, 'New webhook').count()).toBe(0)
    expect(await other.getByText(program.address).count()).toBe(0)
  }
})
