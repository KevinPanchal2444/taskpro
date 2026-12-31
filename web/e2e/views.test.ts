import { afterAll, beforeAll, expect, test } from 'vitest'
import { filled, type Filled, type Somebody } from './filled'

let server: Filled
let ann: Somebody
let bob: Somebody
beforeAll(async () => {
  server = await filled()
  await server.project('OPS', 12)
  await server.project('YARD', 6)
  ann = await server.signIn('ann@example.com', '/w/blue-door/p/OPS?layout=list')
  bob = await server.signIn('bob@example.com', '/w/blue-door')
}, 120_000)
afterAll(() => server.stop())

const rows = ({ page }: Somebody) => page.getByRole('row').count().then(n => n - 1)
const conditions = ({ page }: Somebody) => page.locator('[data-condition]').allInnerTexts()
const buttons = async ({ page }: Somebody) => (await page.locator('[data-filter-bar] button:not([data-condition])').allInnerTexts()).join(', ')
const said = ({ page }: Somebody, text: string) => page.getByText(text).first().waitFor()
/** Adds a condition and ticks its first entries. */
async function only(who: Somebody, field: string, entries: string[]) {
  await who.button('Filter')
  await who.choose(field)
  const panel = who.page.getByRole('dialog')
  for (const name of entries) await panel.getByRole('checkbox', { name, exact: true }).check()
  await who.press('Escape')
}

test('a filter is saved under a name, shared, changed and deleted', { timeout: 120_000 }, async () => {
  const { page } = ann
  await page.getByRole('grid').waitFor()
  expect(await buttons(ann), 'there is nothing to save yet').toBe('Filter')
  await only(ann, 'Priority', ['Urgent', 'High'])
  await page.getByRole('columnheader', { name: 'Due' }).getByRole('button').press('Enter')
  await expect.poll(() => rows(ann)).toBe(4)
  // The list is hidden while it loads in the new order, and what is hidden loses the focus.
  await expect.poll(() => page.evaluate(() => (document.activeElement as HTMLElement).dataset.cell), { message: 'one can go on where one has sorted' }).toBe('due_date')

  await ann.button('Save as view')
  const dialog = page.getByRole('dialog')
  await dialog.waitFor()
  await ann.press('Enter')
  await dialog.getByText('Write a name').waitFor()
  await page.keyboard.type('What presses')
  await ann.to(page.getByRole('checkbox', { name: 'Share this view' }))
  await ann.press('Space')
  await ann.press('Enter')
  await page.waitForURL(url => /\/views\/[-0-9a-f]{36}$/.test(url.pathname) && !url.search)
  await said(ann, 'View "What presses" saved')
  await expect.poll(() => page.locator('main h1').innerText()).toBe('What presses')
  await expect.poll(() => rows(ann)).toBe(4)
  expect(await conditions(ann)).toEqual(['Priority: Urgent or High'])
  expect(await page.getByRole('columnheader', { name: 'Due' }).getAttribute('aria-sort')).toBe('ascending')
  expect(await buttons(ann)).toBe('Filter')

  // Bob has it in his navigation at once, sees the same, and can only make a view of his own from it.
  await bob.page.getByRole('navigation', { name: 'Main' }).getByRole('link', { name: 'What presses' }).click()
  await expect.poll(() => rows(bob)).toBe(4)
  expect(await bob.page.getByRole('button', { name: /^More for the view/ }).count()).toBe(0)
  await bob.page.getByRole('columnheader', { name: 'Key' }).getByRole('button').click()
  await expect.poll(() => buttons(bob)).toBe('Filter, Save as view, Discard changes')
  await bob.page.reload()
  await bob.page.getByRole('grid').waitFor()
  await expect.poll(() => bob.page.getByRole('columnheader', { name: 'Key' }).getAttribute('aria-sort'), { message: 'the address has what was changed' }).toBe('ascending')
  await bob.button('Discard changes')
  await expect.poll(() => new URL(bob.page.url()).search).toBe('')
  await expect.poll(() => bob.page.getByRole('columnheader', { name: 'Due' }).getAttribute('aria-sort')).toBe('ascending')

  // Without a filter is a change too, and a link to that shows it.
  await page.locator('[data-condition="0"]').click()
  await page.getByRole('button', { name: 'Remove filter' }).click()
  await expect.poll(() => rows(ann)).toBe(12)
  await page.reload()
  await expect.poll(() => rows(ann)).toBe(12)
  await page.getByRole('link', { name: 'Board' }).click()
  await page.locator('[data-board]').waitFor()
  await ann.button('Save view')
  await expect.poll(() => new URL(page.url()).search).toBe('')
  await page.locator('[data-board]').waitFor()
  await bob.page.locator('[data-board]').waitFor() // what the owner saves shows at everybody who has it open

  // The menu is still fading out while somebody types in the dialog that it opened. Nothing they typed may go.
  await page.evaluate(() => {
    const slow = new CSSStyleSheet()
    slow.replaceSync('[role=menu] { animation-duration: 0.5s !important }')
    document.adoptedStyleSheets.push(slow)
  })
  const more = page.getByRole('button', { name: 'More for the view What presses' })
  await ann.to(more)
  await ann.press('Enter')
  await ann.choose('Rename')
  await ann.field('Name', 'All of')
  await page.locator('[role=menu]').waitFor({ state: 'detached' })
  await page.keyboard.type(' it')
  await ann.press('Enter')
  await expect.poll(() => bob.page.locator('main h1').innerText()).toBe('All of it')

  // A task opens beside it, and the address of the view stays.
  await page.locator('[data-card]').first().click()
  await page.locator('aside').getByRole('button', { name: 'Close' }).waitFor()
  expect(new URL(page.url()).pathname).toContain('/views/')
  await page.locator('aside').getByRole('button', { name: 'Close' }).click()

  await page.getByRole('button', { name: 'More for the view All of it' }).click()
  await page.getByRole('menuitem', { name: 'Delete view' }).click()
  await page.getByRole('dialog').getByText('loses it too').waitFor()
  await page.getByRole('dialog').getByRole('button', { name: 'Delete view' }).click()
  await page.waitForURL('**/p/OPS')
  await said(ann, 'The view "All of it" is deleted')
  await bob.page.getByRole('heading', { name: 'Not found' }).or(bob.page.getByText(/does not exist/)).first().waitFor()
  expect(ann.faults.concat(bob.faults)).toEqual([])
})

test('a view across all projects, and what it names is gone', { timeout: 90_000 }, async () => {
  const { page } = ann
  await page.goto('/w/blue-door/projects')
  await page.getByRole('link', { name: 'New view' }).click()
  await page.getByRole('grid').waitFor()
  await expect.poll(() => rows(ann), { message: 'what is not finished, of both projects' }).toBe(12)
  await only(ann, 'Project', ['Project YARD'])
  await expect.poll(() => rows(ann)).toBe(4)
  await only(ann, 'Labels', ['Roof'])
  await page.getByRole('main').getByText('No task matches.').waitFor()
  await ann.button('Save as view')
  await page.getByRole('dialog').waitFor()
  await page.keyboard.type('Roofs')
  await ann.press('Enter')
  await page.waitForURL(url => /\/views\/[-0-9a-f]{36}$/.test(url.pathname))
  expect(await conditions(ann)).toEqual(['Progress is not Done or Cancelled', 'Project: Project YARD', 'Labels: Roof'])
  const address = page.url()

  // The status can be changed in the list, with the statuses of the task's own project.
  await page.locator('[data-condition="2"]').click()
  await page.getByRole('button', { name: 'Remove filter' }).click()
  await expect.poll(() => rows(ann)).toBe(4)
  await page.locator('[data-row] [data-cell="status"]').first().click()
  await page.getByRole('menuitemradio', { name: 'Done' }).click()
  await expect.poll(() => rows(ann)).toBe(3)

  await server.put(`delete from labels where name = 'Roof'`)
  await page.goto(address)
  await page.getByText('This filter uses something that was deleted').waitFor()
  expect((await conditions(ann)).at(-1)).toContain('?')
  await page.locator('[data-condition="2"]').click()
  await page.getByRole('button', { name: 'Remove filter' }).click()
  await expect.poll(() => rows(ann)).toBe(3)
  expect(await page.getByText('This filter uses something').count()).toBe(0)
  await bob.page.goto('/w/blue-door/projects')
  await bob.page.getByRole('link', { name: 'New view' }).waitFor()
  expect(await bob.page.getByText('Roofs').count(), 'nobody else sees a view that is not shared').toBe(0)
  expect(ann.faults).toEqual([])
})
