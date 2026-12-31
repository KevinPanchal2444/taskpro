import { afterAll, beforeAll, expect, test } from 'vitest'
import { filled, type Filled, type Somebody } from './filled'

let server: Filled
beforeAll(async () => {
  server = await filled()
  await server.project('OPS', 4)
}, 120_000)
afterAll(() => server?.stop(), 60_000)

/** What the entry of the navigation says to screen readers. */
const entry = ({ page }: Somebody) => page.locator('[data-spine] a[href$="/inbox"]').getAttribute('aria-label')
/** Each task with what stands below it; "!" is unread, for the eyes and for a screen reader. */
const told = ({ page }: Somebody) =>
  page.locator('main li:has([data-told])').evaluateAll(all =>
    all.map(li => `${(li as HTMLElement).dataset.taskRow ?? '-'}: ${[...li.querySelectorAll<HTMLElement>('[data-told]')].map(l => (l.dataset.unread ? '!' : '') + l.dataset.told + (!!l.dataset.unread === l.textContent.includes('Unread') ? '' : ', but a screen reader hears the opposite')).join(' ')}`),
  )
const hasFocus = ({ page }: Somebody, selector: string) => page.evaluate(s => !!document.activeElement?.matches(s), selector)
const patient = { timeout: 10_000 }

test('what Bob is told arrives by itself, is read by opening the task, and is gone on the other device too', { timeout: 150_000 }, async () => {
  const [ann, bob, phone] = await Promise.all([
    server.signIn('ann@example.com', '/w/blue-door/t/OPS-1'),
    server.signIn('bob@example.com', '/w/blue-door/inbox'),
    server.signIn('bob@example.com', '/w/blue-door/projects'),
  ])
  await bob.sees('Nothing unread. You hear from us here when somebody mentions you, gives you a task or changes one you watch.')
  expect(await entry(bob)).toBe('Inbox')

  // Ann gives Bob a task, by which Bob watches it, and changes its status.
  await ann.to(ann.page.locator('[data-field="assignee_id"]'))
  await ann.press('Enter')
  await ann.choose('Bob Ray')
  await expect.poll(() => told(bob), patient).toEqual(['OPS-1: !assigned'])
  await expect.poll(() => ann.page.locator('[data-watchers]').getAttribute('data-watchers')).toBe('1')
  await ann.to(ann.page.locator('[data-field="status_id"]'))
  await ann.press('Enter')
  await ann.choose('Done')
  await expect.poll(() => told(bob), patient).toEqual(['OPS-1: !status_changed !assigned'])
  await bob.sees('Ann Lee changed the status. It is now Done.')
  await bob.sees('Ann Lee assigned this task to you')
  await expect.poll(() => entry(phone), patient).toBe('Inbox, 2 unread')
  expect(await entry(ann)).toBe('Inbox') // One's own changes are no news.

  // Reading it here clears it there. Here it stays in its place until one leaves, also when the task is closed.
  const link = bob.page.locator('[data-open="OPS-1"]')
  await bob.to(link)
  await bob.press('Enter')
  await bob.page.locator('[data-task]').waitFor()
  const readAt = Date.now()
  await expect.poll(() => entry(phone), { timeout: 5_000, interval: 50 }).toBe('Inbox')
  expect(Date.now() - readAt).toBeLessThan(2_000)
  await expect.poll(() => entry(bob)).toBe('Inbox')
  await expect.poll(() => told(bob)).toEqual(['OPS-1: status_changed assigned'])
  await bob.press('Escape')
  await expect.poll(() => hasFocus(bob, '[data-open="OPS-1"]')).toBe(true)
  await bob.button('All')
  await expect.poll(() => told(bob)).toEqual(['OPS-1: status_changed assigned'])
  await bob.button('Unread')
  await bob.sees(/^Nothing unread/)
  expect([...ann.faults, ...bob.faults, ...phone.faults]).toEqual([])
  await Promise.all([ann, bob, phone].map(p => p.page.context().close()))
})

test('watching, letting others watch, stopping, and everything read at once with a way back', { timeout: 150_000 }, async () => {
  const [ann, bob] = await Promise.all([server.signIn('ann@example.com', '/w/blue-door/t/OPS-2'), server.signIn('bob@example.com', '/w/blue-door/projects')])
  const watchers = ({ page }: Somebody) => page.locator('[data-field="watchers"]')
  const menu = async (who: Somebody, entry: string) => {
    await who.to(watchers(who))
    await who.press('Enter')
    await who.to(who.page.getByRole('menuitem', { name: entry, exact: true }), 'ArrowDown')
    await who.press('Enter')
  }
  await menu(ann, 'Watch this task')
  await ann.sees('You watch OPS-2 now')
  await menu(ann, 'Bob Ray')
  await ann.sees('Bob Ray watches OPS-2 now')
  expect(await watchers(ann).innerText()).toContain('Bob Ray')

  const comment = async (text: string) => {
    await ann.button('Write a comment')
    await expect.poll(() => ann.page.getByRole('textbox', { name: 'Comment', exact: true }).getAttribute('contenteditable')).toBe('true')
    await ann.page.keyboard.type(text)
    await ann.press('ControlOrMeta+Enter')
    await ann.page.locator('[data-comment]').filter({ hasText: text }).waitFor()
  }
  await comment('The pump is loud')
  await expect.poll(() => entry(bob), patient).toBe('Inbox, 1 unread')
  await bob.link('Inbox, 1 unread')
  await bob.arrives('**/inbox')
  await bob.sees('“The pump is loud”')

  await bob.button('Mark all as read')
  await bob.sees('Everything is marked as read')
  await bob.sees(/^Nothing unread/)
  await expect.poll(() => entry(bob)).toBe('Inbox')
  expect(await bob.page.getByRole('button', { name: 'Mark all as read' }).count()).toBe(0)
  await bob.button('Undo')
  await expect.poll(() => told(bob)).toEqual(['OPS-2: !commented'])
  await expect.poll(() => entry(bob)).toBe('Inbox, 1 unread')

  // Whoever has the task open reads the news there. After stopping there is none.
  await bob.to(bob.page.locator('[data-open="OPS-2"]'))
  await bob.press('Enter')
  await expect.poll(() => entry(bob)).toBe('Inbox')
  await menu(bob, 'Stop watching')
  await bob.sees('You no longer watch OPS-2. If somebody mentions you there, you still hear of it.')
  expect(await watchers(bob).innerText()).not.toContain('Bob Ray')
  await bob.press('Escape')
  await comment('And it leaks')
  // The server looks for jobs once a second.
  await expect.poll(() => server.ask(`select coalesce(string_agg(state::text, ' '), 'all done') from river.river_job where kind = 'fan_out' and state <> 'completed'`), patient).toBe('all done')
  expect(await server.ask(`select count(*)::text from notifications n join tasks t on t.id = n.task_id where t.number = 2`)).toBe('1')
  expect([...ann.faults, ...bob.faults]).toEqual([])
})

test('from the choice of mails to none about it', { timeout: 60_000 }, async () => {
  const bob = await server.signIn('bob@example.com', '/account/notifications')
  const chosen = () => server.ask(`select concat_ws(' ', settings->'mail'->>'mentioned', settings->'mail'->>'status_changed') from notification_settings`)
  const box = (name: string) => bob.page.getByRole('checkbox', { name })
  await box('Somebody mentions you').waitFor()
  expect([await box('Somebody mentions you').isChecked(), await box('gets a new status').isChecked()]).toEqual([true, false])
  await bob.to(box('Somebody mentions you'))
  await bob.press('Space')
  await bob.to(box('gets a new status'))
  await bob.press('Space')
  await bob.button('Save choice')
  await bob.sees('Your choice for Blue Door is saved')
  expect(await chosen()).toBe('false true')
  await bob.page.reload()
  await box('Somebody mentions you').waitFor()
  expect([await box('Somebody mentions you').isChecked(), await box('gets a new status').isChecked()]).toEqual([false, true])
  expect(bob.faults).toEqual([])
})
