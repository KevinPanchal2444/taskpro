import { afterAll, beforeAll, expect, test } from 'vitest'
import { filled, type Filled } from './filled'

let server: Filled
beforeAll(async () => void (server = await filled()), 300_000)
afterAll(() => server?.stop(), 60_000)

const table = (...lines: string[]) => ({ name: 'Harbour_tasks.csv', mimeType: 'text/csv', buffer: Buffer.from(['Nr;Aufgabe;Status;Priorität;Zuständig;Fällig;Aufwand', ...lines].join('\r\n'), 'latin1') })

test('a table comes in, a newer one changes it, and who looks on sees it at once', { timeout: 170_000 }, async () => {
  const ann = await server.signIn('ann@example.com', '/w/blue-door/settings/general')
  const { page } = ann
  await ann.link('Import')
  await ann.sees('Nothing has been imported yet.')
  await page.locator('input[type=file]').setInputFiles(table('1;Größe prüfen;Offen;Hoch;Bob Ray;31.12.2030;1,5', '2;Ventil bestellen;In Arbeit;;Jörg Müller;05.01.2031;2', '3;;Offen;;;;'))
  await page.waitForURL('**/settings/import/*')
  await ann.sees('Größe prüfen')
  const into = (name: string) => page.getByLabel(name, { exact: true }).locator('option:checked')
  await expect.poll(() => into('Aufgabe').innerText()).toBe('Title')
  expect(await into('Zuständig').innerText()).toBe('Assignee')
  expect(await into('Bob Ray').innerText()).toBe('Bob Ray')
  expect(await into('Jörg Müller').innerText()).toBe('Nobody here')
  expect(await into('Hoch').innerText()).toBe('High')
  expect(await into('In Arbeit').innerText()).toBe('In progress')
  await page.getByLabel('Aufwand').selectOption({ label: 'A new extra field' })
  expect([await page.getByLabel('Name of the project').inputValue(), await page.getByLabel('Key', { exact: true }).inputValue()]).toEqual(['Harbour tasks', 'HT'])
  await ann.field('Name of the project', 'Harbour')
  await ann.field('Key', 'har')

  await ann.button('Check first')
  await ann.sees('2 new tasks')
  await ann.sees('1 task left out')
  await ann.sees('Jörg Müller has no account here, so nobody is assigned.')
  await ann.sees('There is no title.')
  expect(await server.ask('select count(*)::text from tasks')).toMatch(/^0/)
  await ann.button('Import 2 tasks')
  await page.locator('[data-import=finished]').waitFor()
  await ann.link('Open Harbour')
  await ann.sees('Größe prüfen')
  await ann.sees('HAR-2')

  // Bob has the list open while a newer file comes.
  const bob = await server.signIn('bob@example.com', '/w/blue-door/p/HAR')
  await bob.sees('Ventil bestellen')
  await page.goBack()
  await page.locator('input[type=file]').setInputFiles(table('1;Größe messen;Offen;Hoch;Bob Ray;31.12.2030;1,5', '2;Ventil bestellen;In Arbeit;;Jörg Müller;05.01.2031;2', '4;Öl holen;Offen;;;;'))
  await ann.button('Check first')
  await ann.sees('1 task changed')
  await ann.button('Import 2 tasks')
  await page.locator('[data-import=finished]').waitFor()
  await bob.sees('Größe messen')
  await bob.sees('Öl holen')
  expect(await server.ask('select count(*)::text from tasks')).toMatch(/^3/)

  // A key that is taken is told, and nothing was written.
  await ann.link('All imports')
  await ann.sees('Imports so far')
  await page.locator('input[type=file]').setInputFiles(table('1;Something;;;;;'))
  await page.waitForURL('**/settings/import/*')
  await ann.sees('Something')
  // The button is pressed while the key is still on its way, and waits for it.
  await page.route('**/imports/*', async route => {
    if (route.request().method() === 'PATCH') await new Promise(done => setTimeout(done, 1000))
    await route.continue()
  })
  await ann.field('Key', 'HAR')
  await page.getByRole('button', { name: 'Check first' }).click()
  await ann.sees('Another project has this key already. Choose another one.')
  expect(await page.locator('[data-import]').evaluate(e => e.getBoundingClientRect().top < innerHeight)).toBe(true)
  expect(ann.faults).toEqual([])
  expect(bob.faults).toEqual([])

  await bob.page.goto('/w/blue-door/settings/import')
  await bob.sees('This page does not exist')
})
