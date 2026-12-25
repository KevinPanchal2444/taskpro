import { afterAll, beforeAll, expect, test } from 'vitest'
import { filled, type Filled, type Somebody } from './filled'

let server: Filled
beforeAll(async () => void (server = await filled()), 300_000)
afterAll(() => server?.stop(), 60_000)

/** The rows as somebody sees them: for each its cells with | between them. */
const rows = ({ page }: Somebody) => page.locator('[data-row]').evaluateAll(all => all.map(r => [...r.querySelectorAll<HTMLElement>('[data-cell]')].map(c => c.innerText.replace(/\s+/g, ' ').trim()).join('|')))
const shows = (somebody: Somebody, expected: string[]) => expect.poll(() => rows(somebody), { timeout: 5_000 }).toEqual(expected)
const hasFocus = ({ page }: Somebody, row: string, column: string) =>
  expect
    .poll(() => page.evaluate(() => `${document.activeElement?.closest('[data-row]')?.getAttribute('aria-rowindex') ?? 'head'} ${(document.activeElement as HTMLElement)?.dataset.cell}`), { timeout: 3_000 })
    .toBe(`${row} ${column}`)
const address = ({ page }: Somebody) => decodeURIComponent(new URL(page.url()).search)

let ann: Somebody
test('every value is changed in its place with the keyboard alone', { timeout: 90_000 }, async () => {
  await server.project('OPS', 5)
  ann = await server.signIn('ann@example.com', '/w/blue-door/p/OPS')
  await ann.link('List')
  await shows(ann, ['OPS-1|Task 1|In progress|Low|– none|8 Jan 2030', 'OPS-2|Task 2|Done|Medium|– none|4 Jan 2030', 'OPS-3|Task 3|To do|High|– none|11 Jan 2030', 'OPS-4|Task 4|In progress|Urgent|– none|7 Jan 2030', 'OPS-5|Task 5|Done|– none|– none|3 Jan 2030'])
  expect(address(ann)).toBe('?layout=list')
  expect(await ann.page.locator('main nav [aria-current=page]').allTextContents()).toEqual(['List'])

  // One press of the tab key goes into the table, and the arrows go on from there.
  await ann.to(ann.page.getByRole('link', { name: 'Task 1' }))
  await ann.press('ArrowRight')
  await hasFocus(ann, '2', 'status')
  const choose = async (typed: string) => {
    await ann.press('Enter')
    await ann.page.getByRole('menu').waitFor()
    await ann.page.getByRole('menu').getByText(new RegExp(`^${typed}`)).first().waitFor()
    await ann.page.keyboard.type(typed, { delay: 20 })
    await ann.press('Enter')
    await expect.poll(() => ann.page.getByRole('menu').count()).toBe(0)
  }
  await choose('Done')
  await ann.sees('Status of OPS-1: Done')
  await hasFocus(ann, '2', 'status')
  await ann.press('ArrowRight')
  await choose('Urg')
  await ann.sees('Priority of OPS-1: Urgent')
  await ann.press('ArrowRight')
  await choose('Bob')
  await ann.sees('Assignee of OPS-1: Bob Ray')
  await ann.press('ArrowRight')
  await choose('No date')
  await ann.sees('Due date of OPS-1: none')
  await shows(ann, ['OPS-1|Task 1|Done|Urgent|Bob Ray|– none', 'OPS-2|Task 2|Done|Medium|– none|4 Jan 2030', 'OPS-3|Task 3|To do|High|– none|11 Jan 2030', 'OPS-4|Task 4|In progress|Urgent|– none|7 Jan 2030', 'OPS-5|Task 5|Done|– none|– none|3 Jan 2030'])

  // Another day, in the row below.
  await ann.press('j')
  await hasFocus(ann, '3', 'due_date')
  await choose('Another')
  await ann.page.getByLabel('Day', { exact: true }).fill('2031-02-03')
  await ann.button('Set date')
  await ann.sees('Due date of OPS-2: 3 Feb 2031')
  await hasFocus(ann, '3', 'due_date')
  await ann.page.getByRole('button', { name: 'Undo' }).last().click() // the message before it is just leaving
  await expect.poll(() => server.ask(`select due_date::text from tasks where title = 'Task 2'`)).toBe('2030-01-04')

  // Two labels, one after the other, in a column that was not there.
  await ann.button('Columns')
  await ann.press('ArrowDown')
  await ann.to(ann.page.getByRole('menuitemcheckbox', { name: 'Labels' }), 'ArrowDown')
  await ann.press('Enter')
  await ann.press('Escape')
  await ann.to(ann.page.locator('[data-cell][tabindex="0"]'))
  await ann.press('Control+Home')
  await ann.press('End')
  await ann.press('ArrowLeft')
  await hasFocus(ann, '2', 'labels')
  await ann.press('Enter')
  await ann.to(ann.page.getByRole('menuitemcheckbox', { name: 'Roof' }), 'ArrowDown')
  await ann.press('Enter')
  await ann.to(ann.page.getByRole('menuitemcheckbox', { name: 'Water' }), 'ArrowDown')
  await ann.press('Enter')
  await ann.press('Escape')
  await expect.poll(() => server.ask(`select string_agg(l.name, ' ' order by l.name) from task_labels tl join labels l on l.id = label_id join tasks t on t.id = task_id where t.title = 'Task 1'`)).toBe('Roof Water')
  await expect.poll(async () => (await rows(ann))[0]).toBe('OPS-1|Task 1|Done|Urgent|Bob Ray|Roof Water|– none')
})

test('order, columns and filters are in the address, and two people who change the same field hear of each other', { timeout: 60_000 }, async () => {
  const titles = async () => (await rows(ann)).map(r => r.split('|').find(c => c.startsWith('Task'))!.slice(5)).join('')
  const head = (name: string) => ann.page.getByRole('columnheader', { name }).getByRole('button')
  await head('Priority').click()
  await expect.poll(titles).toBe('14325')
  await head('Due').click({ modifiers: ['Shift'] })
  await expect.poll(titles).toBe('41325')
  expect(address(ann)).toBe('?layout=list&columns=key,title,status,priority,assignee,labels,due_date&sort=-priority,due_date')
  expect(await ann.page.getByRole('columnheader', { name: 'Priority' }).getAttribute('aria-sort')).toBe('descending')
  await ann.page.reload()
  await expect.poll(titles).toBe('41325')
  await ann.page.goto(`/w/blue-door/p/OPS?layout=list&columns=title&filter=${encodeURIComponent('[{"field":"priority","op":"in","values":[4,3]}]')}`)
  await shows(ann, ['Task 1', 'Task 3', 'Task 4'])
  await ann.page.goto(`/w/blue-door/p/OPS?layout=list&filter=${encodeURIComponent('[{"field":"text","op":"contains","values":["nothing"]}]')}`)
  await ann.button('Clear filter')
  await expect.poll(titles).toBe('12345')

  // Bob's change comes while the menu of Ann is open and her page does not hear of it.
  const bob = await server.signIn('bob@example.com', '/w/blue-door/p/OPS?layout=list')
  await ann.page.route(/\/(stream|changes)/, route => route.abort())
  await bob.page.locator('[data-row]').nth(2).locator('[data-cell=priority]').click()
  await bob.page.getByRole('menuitemradio', { name: 'Low' }).click()
  await bob.sees('Priority of OPS-3: Low')
  await ann.page.locator('[data-row]').nth(2).locator('[data-cell=priority]').click()
  await ann.page.getByRole('menuitemradio', { name: 'Urgent' }).click()
  await ann.sees('Somebody else was faster. Priority of OPS-3: Low')
  await expect.poll(async () => (await rows(ann))[2]).toContain('|Low|')
  await ann.page.getByRole('button', { name: 'Change to Urgent' }).click()
  await expect.poll(async () => (await rows(bob))[2], { timeout: 5_000 }).toContain('|Urgent|')
  await ann.page.unroute(/\/(stream|changes)/)
  await bob.page.close()
})

test('20,000 tasks scroll without stops', { timeout: 120_000 }, async () => {
  await server.project('BIG', 20_000)
  const { page } = ann
  await page.goto('/w/blue-door/p/BIG?layout=list&columns=key,title,status,priority,assignee,labels,due_date')
  await page.locator('[data-row]').first().waitFor()
  await ann.sees('More than 1,000 tasks')
  // A menu that was opened once does not open by itself when its row comes back.
  await page.locator('[data-row] [data-cell=status]').nth(3).click()
  await ann.press('Escape')
  await hasFocus(ann, '5', 'status') // The row with the focus is always drawn, so the focus has to go to another one.
  await page.locator('[aria-rowindex="7"] [data-cell=title]').focus()
  await page.mouse.move(600, 400)
  await page.mouse.wheel(0, 20_000)
  await expect.poll(() => page.locator('[aria-rowindex="5"]').count()).toBe(0)
  await page.mouse.wheel(0, -20_000)
  await page.locator('[aria-rowindex="5"]').waitFor()
  await page.waitForTimeout(200)
  expect(await page.getByRole('menu').count()).toBe(0)
  await page.evaluate(() => {
    const frames: number[] = ((window as unknown as { frames: number[] }).frames = [])
    const next = (at: number) => frames.push(at) && requestAnimationFrame(next)
    requestAnimationFrame(next)
  })
  for (let i = 0; i < 200; i++) {
    await page.mouse.wheel(0, 400)
    await page.waitForTimeout(10)
  }
  const waits = await page.evaluate(() => (window as unknown as { frames: number[] }).frames.map((at, i, all) => at - (all[i - 1] ?? at)).sort((a, b) => a - b))
  const last = Math.max(...(await page.locator('[data-row]').evaluateAll(all => all.map(r => Number(r.ariaRowIndex)))))
  const drawn = await page.locator('[data-row]').count()
  expect(waits[Math.floor(waits.length * 0.99)]).toBeLessThan(process.env.CI ? 200 : 50) // milliseconds. One long one can come from another program.
  expect(last).toBeGreaterThan(1000)
  expect(drawn).toBeLessThan(80)
  expect(ann.faults.filter(f => !/changes|stream|Failed to load/.test(f))).toEqual([])
})
