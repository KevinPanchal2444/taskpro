import type { Page } from 'playwright'
import { afterAll, beforeAll, beforeEach, expect, test } from 'vitest'
import { filled, type Filled } from './filled'
import { button, patient } from './look'

// What a review of the look has found: where things stand, and what the pages say about what they show.
let server: Filled
let page: Page
const w = '/w/blue-door'

beforeAll(async () => {
  server = await filled()
  await server.project('OPS', 6)
  await server.project('VANS', 1)
  await server.put(`update tasks set deleted_at = now() where project_id = (select id from projects where key = 'VANS')`)
  await server.put(`insert into projects (workspace_id, key, name, visibility, created_by) select w.id, k, n, 'private', u.id from workspaces w, auth.users u, (values ('HR', 'Hiring'), ('LAW', 'Contracts')) x (k, n) where u.name = 'Ann Lee'`)
  await server.put(`insert into project_members (workspace_id, project_id, user_id, role) select p.workspace_id, p.id, u.id, 'manager' from projects p join auth.users u on u.name = case p.key when 'HR' then 'Ann Lee' else 'Bob Ray' end where p.visibility = 'private'`)
  await server.put(`update tasks set assignee_id = created_by, priority = 4, due_date = current_date - 5 where number = 1 and deleted_at is null`)
  page = (await server.signIn('ann@example.com', w)).page
  await page.emulateMedia({ reducedMotion: 'reduce' })
}, 200_000)
afterAll(() => server?.stop())
beforeEach(() => page.setViewportSize({ width: 1280, height: 720 }))

async function open(path: string, width = 1280) {
  await page.setViewportSize({ width, height: 720 })
  await page.goto(path)
  await page.locator('main h1').first().waitFor()
  await expect.poll(() => page.locator('[data-loading]').count(), patient).toBe(0)
}
const place = async (selector: string) => (await page.locator(selector).first().boundingBox())!

test('the names after @ stand whole on a phone, and the page stays light', { timeout: 60_000 }, async () => {
  await open(`${w}/t/OPS-1`, 320)
  await button(page, 'Write a comment').click()
  await expect.poll(() => page.getByRole('textbox', { name: 'Comment' }).getAttribute('contenteditable'), patient).toBe('true')
  await page.keyboard.type('Ask @')
  const names = page.getByRole('listbox', { name: '@' })
  await names.waitFor()
  const { x, width, y, height } = (await names.boundingBox())!
  expect([x >= 0, x + width <= 320, y >= 0, y + height <= 720]).toEqual([true, true, true, true])
  expect(await names.evaluate(e => getComputedStyle(e).boxShadow)).not.toMatch(/\d{4,}px/)
  await page.keyboard.press('Escape')
  await page.keyboard.press('Escape')
})

test('the field of the search stays where it is, and the search says that it knows only what is loaded', { timeout: 60_000 }, async () => {
  await open(w)
  await page.keyboard.press('ControlOrMeta+k')
  const field = page.getByRole('combobox')
  await field.waitFor()
  await page.evaluate(() => Promise.all(document.getAnimations().map(a => a.finished))) // the dialog comes from a little below
  const before = (await field.boundingBox())!.y
  const says = page.getByText('Only tasks that are loaded already')
  expect(await says.count()).toBe(0)
  await field.fill('Task 1')
  await page.getByRole('option', { name: 'Task 1' }).waitFor()
  await says.waitFor()
  expect((await field.boundingBox())!.y).toBe(before)
  await page.keyboard.press('Escape')
})

test('a private project of my own is no project without me', { timeout: 60_000 }, async () => {
  await open(`${w}/projects`)
  await button(page, 'Join Contracts').waitFor()
  expect(await button(page, 'Join Hiring').count()).toBe(0)
  const row = page.getByRole('listitem').filter({ hasText: 'Hiring' })
  const [isPrivate, role] = await Promise.all(['Private', 'Manager'].map(async text => (await row.getByText(text, { exact: true }).boundingBox({ timeout: 2_000 }))!))
  expect(role!.x - (isPrivate!.x + isPrivate!.width)).toBeGreaterThan(8)
})

test('the button of a row stands near its name', { timeout: 60_000 }, async () => {
  await page.setViewportSize({ width: 1600, height: 900 })
  for (const path of [`${w}/projects`, `${w}/settings/people`, `${w}/p/OPS/settings/statuses`, `${w}/p/OPS/settings/people`]) {
    await open(path, 1600)
    const row = await place('[data-person-row]')
    expect(row.width, path).toBeLessThan(800)
  }
})

test('the navigation marks the project of a task, and shows the keys where the names have no room', { timeout: 60_000 }, async () => {
  await open(`${w}/t/OPS-1`)
  const marked = page.getByRole('navigation', { name: 'Main' }).locator('[aria-current]')
  await expect.poll(() => marked.getAttribute('aria-label'), patient).toBe('Project OPS')
  await open(`${w}/p/OPS`, 1000)
  const letters = page.locator('nav [data-letters]:visible')
  await expect.poll(() => letters.evaluateAll(all => all.map(e => (e as HTMLElement).dataset.letters)), patient).toEqual(expect.arrayContaining(['OPS', 'VAN', 'HR']))
})

test('on a phone the board begins in the upper third, and says the name of its column once', { timeout: 60_000 }, async () => {
  await open(`${w}/p/OPS`, 390)
  await page.locator('[data-card]').first().waitFor()
  expect((await place('[data-card]')).y).toBeLessThan(240)
  expect(await page.locator('main').getByText('To do', { exact: true }).filter({ visible: true }).evaluateAll(all => all.filter(e => e.getBoundingClientRect().width > 1).length)).toBe(1)
  await page.getByRole('link', { name: 'Settings of the project' }).waitFor()
  await button(page, 'New task in To do').click()
  await page.getByLabel('Title of a new task in To do').waitFor()
  await page.keyboard.press('Escape')
})

test('a board without tasks says how to begin', { timeout: 60_000 }, async () => {
  await open(`${w}/p/VANS`)
  await page.getByText('This board has no tasks.').waitFor()
  await page.locator('main').getByRole('button', { name: 'Create task' }).click()
  await page.getByLabel('Title of a new task in To do').waitFor()
  expect(await page.getByText('This board has no tasks.').count()).toBe(0)
  await open(`${w}/p/OPS?filter=${encodeURIComponent('[{"field":"text","op":"contains","values":["nowhere"]}]')}`)
  await page.getByText('No task matches.').waitFor()
})

test('on a phone "late" stands first below the title', { timeout: 60_000 }, async () => {
  await open(w, 390)
  const [late, project] = [await place('[data-task-row] [data-in-row=day]'), (await page.locator('[data-task-row]').first().getByText('Project OPS').boundingBox())!]
  expect(late.x).toBeLessThan(project.x)
  expect(Math.abs(late.y + late.height / 2 - (project.y + project.height / 2))).toBeLessThan(4)
})

test('every dialog has a title of the same size', { timeout: 60_000 }, async () => {
  await open(`${w}/projects`)
  const size = async () => page.getByRole('dialog').getByRole('heading').first().evaluate(e => getComputedStyle(e).fontSize)
  await button(page, 'Create project').click()
  await page.getByRole('dialog').waitFor()
  const usual = await size()
  await page.keyboard.press('Escape')
  await page.getByRole('dialog').waitFor({ state: 'detached' })
  await page.keyboard.press('ControlOrMeta+k')
  await page.getByRole('dialog').waitFor()
  expect(await size()).toBe(usual)
})
