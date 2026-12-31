import { readFile } from 'node:fs/promises'
import { afterAll, beforeAll, expect, test } from 'vitest'
import { filled, type Filled } from './filled'

let server: Filled
beforeAll(async () => void (server = await filled()), 300_000)
afterAll(() => server?.stop(), 60_000)

test('a project goes out as a file and comes in again', { timeout: 170_000 }, async () => {
  await server.project('OPS', 12)
  const ann = await server.signIn('ann@example.com', '/w/blue-door/p/OPS/settings/export')
  const { page } = ann
  await ann.sees('You have no exports.')
  const download = async (state = 'finished') => {
    const ready = page.locator(`[data-export=${state}]`).first()
    await ready.waitFor({ timeout: 60_000 })
    const [file] = await Promise.all([page.waitForEvent('download'), ready.getByRole('link').click()])
    return { name: file.suggestedFilename(), content: await readFile(await file.path()) }
  }
  await ann.button('Export this project')
  const project = await download()
  expect(project.name).toMatch(/^blue-door-project-\d{4}-\d\d-\d\d\.zip$/)

  // The settings of the workspace offer the rest, and list all of them.
  await page.goto('/w/blue-door/settings/export')
  await ann.sees('Project OPS')
  await ann.button('Export the audit log')
  await expect.poll(() => page.locator('[data-export=finished]').count(), { timeout: 60_000 }).toBe(2)
  expect((await download()).content.includes('audit.csv')).toBe(true)

  await ann.link('Import')
  await page.locator('input[type=file]').setInputFiles({ name: 'something.zip', mimeType: 'application/zip', buffer: Buffer.from('PK nothing') })
  await ann.sees('This is no export of this product.')
  await page.locator('input[type=file]').setInputFiles({ name: project.name, mimeType: 'application/zip', buffer: project.content })
  await page.waitForURL('**/settings/import/*')
  await ann.sees('12 tasks')
  await ann.sees('Projects in the export')
  expect(await page.getByLabel('Ann Lee', { exact: true }).locator('option:checked').innerText()).toBe('Ann Lee')
  expect(await page.getByLabel('Key', { exact: true }).inputValue()).toBe('OPS2')
  await ann.field('Name of the project', 'Copy')
  await ann.button('Check first')
  await ann.sees('12 new tasks')
  await ann.button('Import 12 tasks')
  await page.locator('[data-import=finished]').waitFor({ timeout: 60_000 })
  await ann.link('Open Copy')
  await ann.sees('OPS2-12')
  expect(ann.faults).toEqual([])

  // Bob is no manager of the project and no administrator.
  const bob = await server.signIn('bob@example.com', '/w/blue-door/p/OPS/settings/export')
  await bob.sees('This page does not exist')
  await bob.page.goto('/w/blue-door/settings/export')
  await bob.sees('This page does not exist')
})
