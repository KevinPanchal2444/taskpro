import { afterAll, beforeAll, expect, test } from 'vitest'
import { filled, type Filled, type Somebody } from './filled'

let server: Filled
let ann: Somebody
let bob: Somebody
beforeAll(async () => {
  server = await filled()
  await server.project('OPS', 14)
  // Six on one day, one on the last day that January shows, two without a date, and one of these is done.
  await server.put(`update tasks set due_date = case when number <= 6 then date '2030-01-16' when number = 7 then '2030-02-03' when number = 8 then '2030-01-08' when number > 12 then null else '2030-03-01' end, priority = 0`)
  ann = await server.signIn('ann@example.com', '/w/blue-door/p/OPS?layout=calendar&day=2030-01-10')
  bob = await server.signIn('bob@example.com', '/w/blue-door/p/OPS?layout=calendar&day=2030-01-10')
}, 120_000)
afterAll(() => server.stop())

const dayOf = ({ page }: Somebody, day: string) => page.locator(`[data-column="${day}"]`)
const on = (who: Somebody, day: string) => dayOf(who, day).locator('[data-card]').allInnerTexts()
const line = ({ page }: Somebody, title: string) => page.locator('[data-card]').filter({ has: page.getByText(title, { exact: true }) })
const title = ({ page }: Somebody) => page.locator('main h2').first().innerText()
const dueOf = (number: number) => server.ask(`select coalesce(due_date::text, 'none') from tasks where number = ${number}`)

test('a month shows its tasks, folds a full day, and goes on to the next', { timeout: 90_000 }, async () => {
  const { page } = ann
  await expect.poll(() => on(ann, '2030-01-08')).toEqual(['Task 8'])
  expect(await title(ann)).toBe('January 2030')
  expect(await page.locator('[data-calendar] [data-column]').count(), 'five weeks and the place without a date').toBe(36)
  expect(await on(ann, '2030-02-03')).toEqual(['Task 7'])
  expect(await on(ann, ''), 'what is done needs no date any more').toEqual(['Task 13'])
  expect(await on(ann, '2030-01-16')).toHaveLength(4)
  await page.getByRole('button', { name: 'Show 2 more tasks on 16 January' }).or(page.getByRole('button', { name: 'Show 2 more tasks on January 16' })).click()
  await expect.poll(() => on(ann, '2030-01-16')).toHaveLength(6)

  await page.getByRole('button', { name: 'Next month' }).click()
  await expect.poll(() => title(ann)).toBe('February 2030')
  await page.keyboard.press('Enter') // the button is still there, and has the focus
  await expect.poll(() => title(ann)).toBe('March 2030')
  await expect.poll(() => on(ann, '2030-03-01')).toHaveLength(4)
  await page.getByRole('button', { name: 'Previous month' }).click()
  await page.getByRole('button', { name: 'Previous month' }).click()
  await expect.poll(() => title(ann)).toBe('January 2030')
  await page.getByRole('button', { name: 'Today' }).click()
  await page.locator('[aria-current=date]').waitFor()
  expect(new URL(page.url()).searchParams.get('day')).toBeNull()
  await page.goto('/w/blue-door/p/OPS?layout=calendar&day=2030-01-16&span=week')
  await expect.poll(() => on(ann, '2030-01-16'), { message: 'a week folds nothing', timeout: 10_000 }).toHaveLength(6)
  expect(await page.locator('[data-calendar] [data-column]').count()).toBe(8)
  expect(ann.faults).toEqual([])
})

test('dragging and the keys change the date in the same way, and others see it', { timeout: 90_000 }, async () => {
  const { page } = ann
  await page.goto('/w/blue-door/p/OPS?layout=calendar&day=2030-01-10')
  const drag = async (name: string, to: string) => {
    const from = (await line(ann, name).boundingBox())!
    const cell = (await dayOf(ann, to).boundingBox())!
    await page.mouse.move(from.x + 30, from.y + 10)
    await page.mouse.down()
    await page.mouse.move(from.x + 45, from.y + 14, { steps: 3 })
    await page.mouse.move(cell.x + 50, cell.y + 60, { steps: 8 })
    await page.mouse.up()
  }
  await line(ann, 'Task 8').waitFor()
  await drag('Task 8', '2030-01-09')
  await expect.poll(() => dueOf(8)).toBe('2030-01-09')
  await expect.poll(() => on(ann, '2030-01-09')).toEqual(['Task 8'])
  await expect.poll(() => on(bob, '2030-01-09')).toEqual(['Task 8'])
  expect(await page.locator('aside').count(), 'letting go opens nothing').toBe(0)

  await line(ann, 'Task 8').focus()
  await page.keyboard.press('Control+Shift+ArrowLeft')
  await expect.poll(() => dueOf(8)).toBe('2030-01-08')
  const focused = () => page.evaluate(() => (document.activeElement as HTMLElement).innerText)
  await expect.poll(focused).toBe('Task 8')
  // Down onto a full day: it unfolds, so that the task and the focus stay in sight.
  await page.keyboard.press('Control+Shift+ArrowDown')
  await page.keyboard.press('Control+Shift+ArrowRight')
  await expect.poll(() => dueOf(8)).toBe('2030-01-16')
  await expect.poll(focused).toBe('Task 8')
  await expect.poll(() => on(ann, '2030-01-16')).toHaveLength(7)
  // Over the end of what is shown: the calendar goes along.
  await line(ann, 'Task 7').focus()
  await page.keyboard.press('Control+Shift+ArrowRight')
  await expect.poll(() => title(ann)).toBe('February 2030')
  await expect.poll(() => on(ann, '2030-02-04')).toEqual(['Task 7'])
  await expect.poll(focused).toBe('Task 7')

  // To the side and back: without a date, and with one again.
  await drag('Task 7', '')
  await expect.poll(() => dueOf(7)).toBe('none')
  // For a moment it stands where it was let go, below the other one. A press would then meet that one.
  const heightOf = async (name: string) => (await line(ann, name).boundingBox())!.y
  await expect.poll(async () => (await heightOf('Task 7')) < (await heightOf('Task 13'))).toBe(true)
  await drag('Task 7', '2030-02-12')
  await expect.poll(() => dueOf(7)).toBe('2030-02-12')
  await page.getByRole('button', { name: 'Undo' }).last().click()
  await expect.poll(() => dueOf(7)).toBe('none')

  // The letter for the date opens the same menu as everywhere, and Enter opens the task.
  await line(ann, 'Task 7').focus()
  await page.keyboard.press('d')
  await page.getByRole('menuitemradio', { name: 'Today' }).click()
  await expect.poll(() => dueOf(7)).not.toBe('none')
  await line(ann, 'Task 13').focus()
  await page.keyboard.press('Enter')
  await page.locator('aside').getByRole('button', { name: 'Close' }).waitFor()
  expect(ann.faults.concat(bob.faults)).toEqual([])
})

test('on a phone the days stand below each other, and a calendar can be saved as a view', { timeout: 60_000 }, async () => {
  const { page } = bob
  await page.goto('/w/blue-door/views/new?layout=calendar&day=2030-01-10')
  await line(bob, 'Task 1').waitFor()
  await bob.button('Save as view')
  await page.getByRole('dialog').waitFor()
  await page.keyboard.type('What is due')
  await bob.press('Enter')
  await page.waitForURL(url => /\/views\/[-0-9a-f]{36}$/.test(url.pathname))
  await page.locator('[data-calendar]').waitFor()
  expect(await server.ask(`select layout from views where name = 'What is due'`)).toBe('calendar')
  await page.setViewportSize({ width: 375, height: 720 })
  await page.goto(`${new URL(page.url()).pathname}?day=2030-01-10`)
  await expect.poll(() => on(bob, '2030-01-16'), { message: 'without what is done, as every new view' }).toEqual(['Task 1', 'Task 3', 'Task 4', 'Task 6'])
  await page.goto('/w/blue-door/p/OPS?layout=calendar&day=2030-01-10')
  await expect.poll(() => on(bob, '2030-01-16'), { message: 'nothing is folded' }).toHaveLength(7)
  const days = await page.locator('[data-calendar] [data-column]').evaluateAll(all => all.map(e => (e as HTMLElement).dataset.column))
  expect(days, 'only days with tasks').toEqual(['2030-01-16', ''])
  expect(bob.faults).toEqual([])
})
