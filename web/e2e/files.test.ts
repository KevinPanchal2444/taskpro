import type { Page } from 'playwright'
import { afterAll, beforeAll, expect, test } from 'vitest'
import { filled, type Filled, type Somebody } from './filled'

let server: Filled
let ann: Somebody

beforeAll(async () => {
  server = await filled()
  await server.project('OPS', 12)
  ann = await server.signIn('ann@example.com', '/w/blue-door/t/OPS-1')
  ann.page.on('filechooser', () => {}) // from now on. Begun together with the press, it came too late now and then, and the browser opened a window of its own
}, 120_000)
afterAll(() => server.stop())

type Given = { name: string; bytes?: number; colour?: string }
/** Files as the browser gives them to the page: of so many bytes, or a picture of one colour. */
const hold = (page: Page, given: Given[]) =>
  page.evaluateHandle(async given => {
    const all = new DataTransfer()
    for (const { name, bytes = 10, colour } of given) {
      const canvas = Object.assign(document.createElement('canvas'), { width: 600, height: 400 })
      const pen = canvas.getContext('2d')!
      pen.fillStyle = colour ?? ''
      pen.fillRect(0, 0, 600, 400)
      const content = colour ? await new Promise<Blob>(done => canvas.toBlob(b => done(b!), 'image/png')) : new Uint8Array(bytes)
      all.items.add(new File([content], name, { type: colour ? 'image/png' : '' }))
    }
    return all
  }, given)
const attached = (task: number) =>
  server.ask(`select coalesce(string_agg(f.name, ' ' order by f.name), '') from files f join tasks t on t.id = f.task_id where t.number = ${task} and f.deleted_at is null`)
/** Really drawn, and not only its place. */
const isDrawn = (page: Page, picture: string) => expect.poll(() => page.locator(picture).first().evaluate(i => (i as HTMLImageElement).naturalWidth), { timeout: 20_000 }).toBeGreaterThan(0)

test('ten files dropped together arrive, one that is too large is explained, and the keys do the rest', { timeout: 90_000 }, async () => {
  const { page } = ann
  const names = [...'12345678'].map(n => `plan-${n}.txt`)
  const dataTransfer = await hold(page, [...names.map(name => ({ name })), { name: 'a-red.png', colour: 'red' }, { name: 'b-blue.png', colour: 'blue' }, { name: 'whole-depot.zip', bytes: 51_200_000 }])
  await page.dispatchEvent('[data-task]', 'dragover', { dataTransfer })
  await ann.sees('Drop to add to OPS-1')
  await page.dispatchEvent('[data-task]', 'drop', { dataTransfer })
  await ann.sees('This file has 51.2 MB. The server takes 50 MB at most.')
  await expect.poll(() => attached(1), { timeout: 30_000 }).toBe(['a-red.png', 'b-blue.png', ...names].join(' '))
  await expect.poll(() => page.locator('[data-file]').count()).toBe(10)
  expect(await page.locator('[data-drop]').count()).toBe(0)

  await ann.button('Remove: whole-depot.zip')
  await expect.poll(() => page.locator('[data-upload]').count()).toBe(0)
  await expect.poll(() => page.evaluate(() => document.activeElement?.textContent)).toBe('Add files')

  await isDrawn(page, '[data-file] img')
  const red = page.getByRole('button', { name: /^a-red\.png/ })
  await ann.to(red)
  await ann.press('Enter')
  const large = page.getByRole('dialog').getByRole('img')
  await isDrawn(page, '[role=dialog] img')
  expect(await large.getAttribute('alt')).toBe('a-red.png')
  for (const [key, name] of [['ArrowRight', 'b-blue.png'], ['ArrowRight', 'a-red.png'], ['ArrowLeft', 'b-blue.png']] as const) {
    await ann.press(key)
    await expect.poll(() => large.getAttribute('alt')).toBe(name)
  }
  await ann.press('Escape')
  await page.getByRole('dialog').waitFor({ state: 'detached' })
  await expect.poll(() => red.evaluate(e => e === document.activeElement)).toBe(true)

  await ann.button('Delete plan-1.txt')
  await ann.confirm('Delete file')
  await expect.poll(() => attached(1)).not.toContain('plan-1')
  await expect.poll(() => page.locator('[data-file]').count()).toBe(9)

  await ann.to(page.getByRole('link', { name: /^plan-2\.txt/ }))
  const [download] = await Promise.all([page.waitForEvent('download'), ann.press('Enter')])
  expect(download.suggestedFilename()).toBe('plan-2.txt')
  expect(ann.faults).toEqual([])
})

test('a picture in a new comment belongs to it, and somebody else sees it at once', { timeout: 90_000 }, async () => {
  const { page } = ann
  const bob = await server.signIn('bob@example.com', '/w/blue-door/t/OPS-2')
  await page.goto('/w/blue-door/t/OPS-2')
  await ann.button('Write a comment')
  const field = page.getByRole('textbox', { name: 'Comment', exact: true })
  await expect.poll(() => field.getAttribute('contenteditable')).toBe('true')
  const clipboardData = await hold(page, [{ name: 'pump.png', colour: 'green' }])
  await field.evaluate((e, clipboardData) => {
    const paste = new ClipboardEvent('paste', { bubbles: true, cancelable: true })
    Object.defineProperty(paste, 'clipboardData', { value: clipboardData }) // Firefox may leave out what the constructor gets
    e.dispatchEvent(paste)
  }, clipboardData)
  await isDrawn(page, '[data-writer] img:not(.ProseMirror-separator)')
  expect(await attached(2), 'it is not a part of the task before the comment is').toBe('')
  await page.keyboard.type('The pump')
  await ann.press('ControlOrMeta+Enter')
  for (const { page } of [ann, bob]) {
    await isDrawn(page, '[data-comment] [data-text] img')
    await isDrawn(page, '[data-file] img')
  }
  expect(await server.ask(`select count(*)::text from files f join comments c on c.id = f.comment_id where c.body like '%file:' || f.id || '%'`)).toBe('1')
  await bob.to(bob.page.getByRole('button', { name: 'Enlarge pump.png' }))
  await bob.press('Enter')
  await isDrawn(bob.page, '[role=dialog] img')
  expect([...ann.faults, ...bob.faults]).toEqual([])
})

test('a file for the description that did not arrive can be sent again, and saving waits for it', { timeout: 90_000 }, async () => {
  const { page } = ann
  await page.goto('/w/blue-door/t/OPS-3')
  await ann.button('Add a description')
  const field = page.getByRole('textbox', { name: 'Description', exact: true })
  await expect.poll(() => field.getAttribute('contenteditable')).toBe('true')
  await page.keyboard.type('See ')
  await page.route('**/files?*', route => route.abort(), { times: 1 })
  await ann.to(page.getByRole('button', { name: 'Add files' }).first()) // below the text; the other one is for the task
  const [chooser] = await Promise.all([page.waitForEvent('filechooser'), ann.press('Enter')])
  await chooser.setFiles({ name: 'manual.pdf', mimeType: '', buffer: Buffer.from('%PDF-1.7') })
  await ann.sees('The server did not answer.')
  await ann.button('Save')
  await ann.sees(/^Not every file has arrived/)
  await ann.button('Try again: manual.pdf')
  await page.locator('[data-writer]').getByText('manual.pdf').waitFor()
  await ann.button('Save')
  await page.locator('[data-edit-description]').waitFor()
  expect(await page.locator('[data-text] a').evaluate(a => [a.textContent, (a as HTMLAnchorElement).download])).toEqual(['manual.pdf', 'manual.pdf'])
  expect(await attached(3)).toBe('manual.pdf')
})

test('the own picture, and everybody sees it beside the name', { timeout: 60_000 }, async () => {
  const { page } = ann
  await page.goto('/account/profile')
  const choose = async (file: { name: string; buffer: Buffer }) => {
    const [chooser] = await Promise.all([page.waitForEvent('filechooser'), ann.button('Choose a picture')])
    await chooser.setFiles({ mimeType: 'image/png', ...file })
  }
  await choose({ name: 'no.png', buffer: Buffer.from('a text') })
  await ann.sees('This is no picture that can be used, or it is damaged')
  const picture = await (await hold(page, [{ name: 'me.png', colour: 'orange' }])).evaluate(async all => [...new Uint8Array(await all.files[0]!.arrayBuffer())])
  await choose({ name: 'me.png', buffer: Buffer.from(picture) })
  await ann.sees('Your picture is saved')
  await isDrawn(page, 'main img')
  await isDrawn(page, 'nav img')
  await page.goto('/w/blue-door/settings/people')
  await isDrawn(page, '[data-person-row] img')
  await page.goto('/account/profile')
  await ann.button('Remove')
  await ann.sees('Your picture is removed')
  await expect.poll(() => page.locator('main img').count()).toBe(0)
  expect(ann.faults).toEqual([])
})
