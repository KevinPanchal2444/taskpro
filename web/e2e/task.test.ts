import { readFileSync } from 'node:fs'
import { afterAll, beforeAll, expect, test } from 'vitest'
import { filled, password, type Filled, type Somebody } from './filled'

let server: Filled
let ann: Somebody
let bob: Somebody

beforeAll(async () => {
  server = await filled()
  await server.project('OPS', 12)
  ;[ann, bob] = await Promise.all([server.signIn('ann@example.com', '/w/blue-door/p/OPS?layout=list'), server.signIn('bob@example.com', '/w/blue-door/t/OPS-1')])
}, 120_000)
afterAll(() => server.stop())

const task = (who: Somebody, key: string) => who.page.goto(`/w/blue-door/t/${key}`)
const descriptionOf = (key: string) => server.ask(`select coalesce(description, '') from tasks where number = ${key.split('-')[1]}`)
const writing = (who: Somebody, name = 'Description') => who.page.getByRole('textbox', { name, exact: true })
/** Waits for the editor itself, not for the plain field that stands there first. */
const editor = async (who: Somebody, name?: string) => {
  const field = writing(who, name)
  await expect.poll(() => field.getAttribute('contenteditable')).toBe('true')
  return field
}
/** Several times, because just after it got the focus the editor puts the caret back to where it was. */
const toStart = ({ page }: Somebody) =>
  expect
    .poll(async () => {
      await page.keyboard.press('ControlOrMeta+Home')
      await page.waitForTimeout(200)
      return page.evaluate(() => getSelection()?.anchorOffset)
    })
    .toBe(0)

test('beside the list, with the keyboard alone: title, fields, subtasks, a comment, the history, the bin', { timeout: 90_000 }, async () => {
  const { page } = ann
  const scripts: string[] = []
  page.on('request', r => scripts.push(r.url()))
  await ann.to(page.getByRole('link', { name: 'Task 1', exact: true })) // the tab key goes into the list, and arrows go on there
  await ann.press('ArrowDown')
  await ann.press('Enter')
  await page.waitForURL('**/p/OPS?layout=list&task=OPS-2')
  await expect.poll(() => page.evaluate(() => document.activeElement?.hasAttribute('data-close'))).toBe(true)

  await ann.button('Task 2')
  await page.keyboard.press('ControlOrMeta+a')
  await page.keyboard.type('Count the lamps')
  await ann.press('Enter')
  await page.getByRole('row').getByText('Count the lamps').waitFor()
  await expect.poll(() => page.evaluate(() => document.activeElement?.textContent)).toBe('Count the lamps')
  await ann.press('Enter')
  await page.keyboard.type('Something else')
  await ann.press('Escape')
  await expect.poll(() => server.ask(`select title from tasks where number = 2`)).toBe('Count the lamps')

  const field = page.locator('aside [data-field=assignee_id]')
  await ann.to(field)
  await ann.press('Enter')
  await ann.choose('Bob')
  await expect.poll(() => field.innerText()).toContain('Bob Ray')

  await ann.button('Add a subtask')
  // The first one is slow on its way. The second one must not overtake it.
  await page.route('**/tasks', async route => { await new Promise(done => setTimeout(done, 1000)); await route.continue() }, { times: 1 })
  for (const title of ['Buy oil', 'Clean the glass']) {
    await page.keyboard.type(title)
    await ann.press('Enter')
  }
  for (const title of ['Buy oil', 'Clean the glass']) await page.locator('aside').getByRole('link', { name: title }).waitFor()
  expect(await server.ask(`select string_agg(title, ', ' order by number) from tasks where parent_id is not null`)).toBe('Buy oil, Clean the glass')
  await ann.press('Escape')
  await ann.to(page.getByRole('checkbox', { name: 'Done: Buy oil' }))
  await ann.press('Space')
  await ann.sees('1 of 2 done')

  const editorScripts = () => scripts.filter(s => /\/Editor-/.test(s)).length
  expect(editorScripts(), 'the editor comes only when somebody writes').toBe(0)
  await ann.button('Write a comment')
  await editor(ann, 'Comment')
  expect(editorScripts()).toBe(1)
  await page.keyboard.type('Ask @Bo')
  await page.getByRole('option', { name: 'Bob Ray' }).waitFor()
  await ann.press('Enter')
  await page.keyboard.type('about OPS-1')
  await ann.press('ControlOrMeta+Enter')
  await page.locator('[data-comment]').getByText('@Bob Ray').waitFor()
  expect(await page.locator('[data-comment] [data-text]').innerText()).toBe('Ask @Bob Ray about OPS-1')
  expect(await page.locator('[data-comment]').getByRole('link').allInnerTexts()).toEqual(['OPS-1'])
  expect(await server.ask(`select count(*)::text from comments`)).toBe('1')

  await ann.sees('Ann Lee changed the title from “Task 2” to “Count the lamps” and set the assignee to Bob Ray')

  // Changed, and deleted for good, which it asks about.
  const more = page.getByRole('button', { name: 'More for the comment of Ann Lee' })
  await more.click()
  await page.getByRole('menuitem', { name: 'Change' }).click()
  await editor(ann, 'Comment')
  await page.keyboard.type('!')
  await ann.press('ControlOrMeta+Enter')
  await page.locator('[data-comment]').getByText('· changed').waitFor()
  expect(await page.locator('[data-comment] [data-text]').innerText()).toBe('Ask @Bob Ray about OPS-1!')
  await more.click()
  await page.getByRole('menuitem', { name: 'Delete comment' }).click()
  await ann.confirm('Delete comment')
  await ann.sees('Ann Lee deleted a comment')
  expect(await page.locator('[data-comment]').count()).toBe(0)

  // Into a subtask, back to its parent, and away: the focus goes back to the row.
  await page.locator('aside').getByRole('link', { name: 'Buy oil' }).click()
  await page.waitForURL('**task=OPS-13')
  await page.locator('aside nav').getByRole('link', { name: 'OPS-2' }).click()
  await page.waitForURL('**task=OPS-2')
  await ann.press('Escape')
  await page.waitForURL('**/p/OPS?layout=list')
  await expect.poll(() => page.locator('aside').count()).toBe(0)
  await expect.poll(() => page.evaluate(() => document.activeElement?.closest<HTMLElement>('[data-row]')?.innerText)).toContain('OPS-2')

  await task(ann, 'OPS-2')
  await ann.button('More')
  await page.getByRole('menuitem', { name: 'Delete task' }).click()
  await ann.sees('OPS-2 is in the bin for 30 days, with 2 subtasks')
  await ann.sees('Ann Lee put this task into the bin.')
  await ann.button('Undo')
  await ann.sees('OPS-2 is back')
  await expect.poll(() => page.getByText('put this task into the bin.').count()).toBe(0)
  await page.goto('/w/blue-door/t/OPS-999')
  await ann.sees('This page does not exist, or you may not see it')
  expect(ann.faults.filter(f => !f.includes('404'))).toEqual([])
})

test('two people write the same description: both see both texts and none is lost', { timeout: 90_000 }, async () => {
  for (const [who, text] of [[ann, 'From Ann'], [bob, 'From Bob']] as const) {
    await task(who, 'OPS-3')
    await who.button('Add a description')
    await editor(who)
    await who.page.keyboard.type(text)
  }
  await ann.button('Save')
  await expect.poll(() => descriptionOf('OPS-3')).toBe('From Ann')
  await bob.sees('Somebody else has changed this text meanwhile. When you save, you will see both.')
  await bob.button('Save')
  const dialog = bob.page.getByRole('dialog', { name: 'Ann Lee has changed this text too' })
  await dialog.waitFor()
  expect(await dialog.locator('[data-text]').allInnerTexts()).toEqual(['From Bob', 'From Ann'])
  expect(await descriptionOf('OPS-3')).toBe('From Ann')

  // Esc goes on with the own text, with the other one below.
  await bob.press('Escape')
  await bob.sees('Text of Ann Lee')
  expect(await (await editor(bob)).innerText()).toBe('From Bob')
  await (await editor(bob)).press('End')
  await bob.page.keyboard.type(' and Ann')
  await bob.button('Save')
  await expect.poll(() => descriptionOf('OPS-3')).toBe('From Bob and Ann')

  // Theirs, and with "Undo" the own one is there again.
  for (const [who, text] of [[bob, 'Second of Bob '], [ann, 'Second of Ann ']] as const) {
    await who.sees('From Bob and Ann')
    await who.button('Edit')
    await editor(who)
    await toStart(who)
    await who.page.keyboard.type(text)
  }
  await ann.button('Save')
  await expect.poll(() => descriptionOf('OPS-3')).toBe('Second of Ann From Bob and Ann')
  await bob.button('Save')
  await bob.confirm('Use theirs')
  await bob.sees('Second of Ann From Bob and Ann')
  await bob.button('Undo')
  expect(await (await editor(bob)).innerText()).toBe('Second of Bob From Bob and Ann')
  await bob.button('Save')
  await expect.poll(() => descriptionOf('OPS-3')).toBe('Second of Bob From Bob and Ann')
})

test('what somebody typed is there again after closing the tab, without a connection and after the session has ended', { timeout: 90_000 }, async () => {
  await task(ann, 'OPS-4')
  await ann.button('Add a description')
  await editor(ann)
  await ann.page.keyboard.type('Half a sent')
  // Closed at once, before the pause after which it is kept.
  const other = await ann.page.context().newPage()
  await Promise.all([ann.page.waitForEvent('close'), ann.page.close({ runBeforeUnload: true })]) // Firefox takes a moment
  ann = { ...ann, page: other, press: key => other.keyboard.press(key) }
  // The page looks for it only once, and a closed tab can hand it over a moment later.
  await expect
    .poll(
      async () => {
        await other.goto('/w/blue-door/t/OPS-4')
        await other.getByRole('button', { name: 'Write a comment' }).waitFor()
        return other.getByText('You have an unsaved text').count()
      },
      { timeout: 20_000 },
    )
    .toBe(1)
  await other.getByRole('button', { name: 'Continue' }).click()
  await expect.poll(async () => (await editor(ann)).innerText()).toBe('Half a sent')
  await (await editor(ann)).press('End')
  await other.keyboard.type('ence')

  await other.context().setOffline(true)
  await other.getByRole('button', { name: 'Save' }).click()
  await other.getByRole('alert').getByText(/./).first().waitFor()
  expect(await (await editor(ann)).innerText()).toBe('Half a sentence')
  await other.context().setOffline(false)

  await server.put(`update auth.sessions s set ended_at = now() from auth.users u where u.id = s.user_id and u.name = 'Ann Lee' and ended_at is null`)
  await other.getByRole('button', { name: 'Save' }).click()
  await other.getByLabel('Password', { exact: true }).waitFor()
  expect(await other.evaluate(() => JSON.stringify(localStorage))).toContain('Half a sentence')
  await other.getByLabel('Password', { exact: true }).fill(password)
  await other.keyboard.press('Enter') // what was asked before goes on by itself then
  await expect.poll(() => descriptionOf('OPS-4'), { timeout: 10_000 }).toBe('Half a sentence') // looking at a password is slow on purpose
  await other.reload()
  await other.getByText('Half a sentence').waitFor()
  expect(await other.getByText('You have an unsaved text').count()).toBe(0)

  // The answer to a comment gets lost. Sending it again makes no second one.
  await other.getByRole('button', { name: 'Write a comment' }).click()
  await editor(ann, 'Comment')
  await other.keyboard.type('Once')
  await other.route('**/comments', async route => {
    if (route.request().method() !== 'POST') return route.continue()
    await route.fetch()
    await route.abort()
  })
  await other.keyboard.press('ControlOrMeta+Enter')
  await other.getByRole('alert').getByText(/./).first().waitFor()
  await other.unroute('**/comments')
  await other.keyboard.press('ControlOrMeta+Enter')
  await other.locator('[data-comment]').getByText('Once').waitFor()
  expect(await server.ask(`select count(*)::text from comments where body = 'Once'`)).toBe('1')
})

test('texts that attack run nothing, for reading and in the editor', { timeout: 90_000 }, async () => {
  const { page } = bob
  const attacks = readFileSync('../testdata/markdown/attacks.txt', 'utf8').split(/^=== .*\n/m).slice(1)
  const outside: string[] = []
  page.on('dialog', d => (outside.push(`a dialog: ${d.message()}`), void d.dismiss()))
  page.on('request', r => !r.url().startsWith(server.address) && !/^(data|blob):/.test(r.url()) && outside.push(r.url()))
  bob.faults.length = 0
  await server.put(`update tasks set description = convert_from(decode('${Buffer.from(attacks.join('\n\n')).toString('base64')}', 'base64'), 'UTF8') where number = 5`)
  await task(bob, 'OPS-5')
  await page.locator('[data-text] > p').first().waitFor()
  expect(await page.locator('[data-text]').locator('script, img, svg, iframe, object, form, [onerror], [onload], [onclick], [onmouseover]').count()).toBe(0)
  for (const href of await page.locator('[data-text] a').evaluateAll(all => all.map(a => a.getAttribute('href')))) expect(href).toMatch(/^(https?:|mailto:|\/w\/blue-door\/t\/)/i)
  await bob.button('Edit')
  const field = await editor(bob)
  await page.waitForTimeout(500)
  expect(await field.locator('script, iframe, object, form, [onerror], [onload], [onclick], [onmouseover], a[href^="javascript" i], a[href^="data" i], img:not(.ProseMirror-separator)').count()).toBe(0)
  expect(outside).toEqual([])
  // Whoever only looks changes nothing, although the editor would write this text in another way.
  await bob.press('Escape') // out of the text, in which the tab key moves inside tables and lists
  await bob.button('Cancel')
  await page.waitForTimeout(500)
  expect(await page.getByText('Your text was discarded').count()).toBe(0)
  expect(await page.evaluate(() => Object.keys(localStorage).filter(k => k.includes(':draft:')))).toEqual([])
  expect(bob.faults).toEqual([])
})
