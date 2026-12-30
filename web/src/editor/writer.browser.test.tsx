import { createRef } from 'react'
import { beforeEach, expect, test, vi } from 'vitest'
import { page, userEvent } from 'vitest/browser'
import { show } from '../show'
import { Writer, type Writer as Handle } from './Writer'

const people = [
  { id: 'a11', name: 'Ann Lee' },
  { id: 'b0b', name: 'Bob Ray' },
  { id: 'bea', name: 'Béa Ruiz' },
]
const dot = 'data:image/gif;base64,R0lGODlhAQABAAAAACH5BAEKAAEALAAAAAABAAEAAAICTAEAOw=='
const keys = (text: string) => userEvent.keyboard(text)
const [onSend, onLeave, onChange, onFiles] = [vi.fn(), vi.fn(), vi.fn(), vi.fn()]
let writer = createRef<Handle>()

async function write(start = '') {
  writer = createRef()
  show(<Writer ref={writer} label="Text" start={start} people={people} nameOf={id => people.find(p => p.id === id)?.name} previewOf={() => dot} {...{ onSend, onLeave, onChange, onFiles }} />)
  await expect.element(page.getByRole('toolbar')).toBeVisible()
  await expect.element(page.getByRole('textbox')).toHaveFocus()
  // Just after it got the focus, the editor puts the caret back to where it was.
  await new Promise(done => setTimeout(done, 100))
}
const reads = (text: string) => expect.poll(() => writer.current!.read()).toBe(text)
const all = '{Control>}a{/Control}'
beforeEach(() => vi.clearAllMocks())

test.each([
  ['Heading 1', '# Lamps'],
  ['Heading 3', '### Lamps'],
  ['Quote', '> Lamps'],
  ['Code block', '```\nLamps\n```'],
  ['List', '- Lamps'],
  ['Numbered list', '1. Lamps'],
  ['Checklist', '- [ ] Lamps'],
])('the menu makes a paragraph into %s, and into text again', async (kind, markdown) => {
  await write('Lamps')
  for (const [name, text] of [[kind, markdown], ['Text', 'Lamps']] as const) {
    await page.getByRole('button', { name: /^Kind of paragraph/ }).click()
    await page.getByRole('menuitemradio', { name, exact: true }).click()
    await reads(text)
    await expect.element(page.getByRole('textbox')).toHaveFocus()
  }
})

test('from one kind of list to another', async () => {
  await write('- Lamps')
  for (const [name, text] of [['Checklist', '- [ ] Lamps'], ['Numbered list', '1. Lamps'], ['Checklist', '1. [ ] Lamps'], ['Numbered list', '1. Lamps'], ['Checklist', '1. [ ] Lamps'], ['List', '- Lamps']] as const) {
    await page.getByRole('button', { name: /^Kind of paragraph/ }).click()
    await page.getByRole('menuitemradio', { name, exact: true }).click()
    await reads(text)
  }
})

test('the marks, by button and by typing them as Markdown', async () => {
  await write('Lamps')
  for (const [name, text] of [['Bold', '**Lamps**'], ['Italic', '*Lamps*'], ['Struck through', '~~Lamps~~'], ['Code', '`Lamps`']] as const) {
    await keys(all)
    await page.getByRole('button', { name, exact: true }).click()
    await reads(text)
    await expect.element(page.getByRole('button', { name, exact: true })).toHaveAttribute('aria-pressed', 'true')
    await page.getByRole('button', { name, exact: true }).click()
    await reads('Lamps')
  }
  await keys(`${all}{Backspace}`)
  await keys('one **two** three')
  await reads('one **two** three')
  await keys('{Enter}# Four{Enter}- five{Enter}six')
  await reads('one **two** three\n\n# Four\n\n- five\n- six')
})

test('a link: set, changed, taken away, and never one that runs something', async () => {
  const set = async (address: string) => {
    await page.getByRole('button', { name: 'Link', exact: true }).click()
    await page.getByLabelText('Address').fill(address)
    await page.getByRole('button', { name: 'Set link' }).click()
  }
  await write('Lamps')
  await keys(all)
  await set('javascript:alert(1)')
  await expect.element(page.getByText('Links go to web pages', { exact: false })).toBeVisible()
  await page.getByLabelText('Address').fill('example.com/a')
  await page.getByRole('button', { name: 'Set link' }).click()
  await reads('[Lamps](https://example.com/a)')
  await set('ann@example.com')
  await reads('[Lamps](mailto:ann@example.com)')
  await set('')
  await reads('Lamps')
})

test('a table: made, larger, smaller, gone', async () => {
  await write()
  const choose = async (name: string) => {
    await page.getByRole('button', { name: 'Table' }).click()
    await page.getByRole('menuitem', { name }).click()
    // With the next frame, which can take long on a busy computer.
    await expect.element(page.getByRole('textbox')).toHaveFocus()
    await new Promise(done => setTimeout(done, 100))
  }
  const size = () => {
    const rows = [...document.querySelectorAll('tr')]
    return `${rows.length} x ${rows[0]?.children.length ?? 0}`
  }
  await choose('Insert table')
  await expect.poll(size).toBe('3 x 3')
  await keys('Room{Tab}Lamps')
  await choose('Add row below')
  await choose('Add column after')
  await expect.poll(size).toBe('4 x 4')
  expect(writer.current!.read()).toMatch(/^\| Room +\| Lamps +\|/)
  await choose('Delete column')
  await choose('Delete row')
  await expect.poll(size).toBe('3 x 3')
  await choose('Delete table')
  await reads('')
})

test('boxes to tick: typed, in a list too, and pressed', async () => {
  await write()
  await keys('[[ ] oil{Enter}glass')
  await reads('- [ ] oil\n- [ ] glass')
  await page.getByRole('checkbox').first().click()
  await reads('- [x] oil\n- [ ] glass')
  await page.getByRole('checkbox').first().click()
  await reads('- [ ] oil\n- [ ] glass')
  await write('- lamps')
  await expect
    .poll(async () => {
      await keys('{Home}')
      await new Promise(done => setTimeout(done, 100))
      return getSelection()?.anchorOffset
    })
    .toBe(0)
  await keys('[[x] ')
  await reads('- [x] lamps')
})

test('somebody is named with @, by keys or with the mouse', async () => {
  await write()
  await keys('Ask @b')
  await expect.element(page.getByRole('option', { name: 'Béa Ruiz' })).toBeVisible()
  expect(page.getByRole('option').elements().length).toBe(2)
  await keys('{ArrowDown}{Enter}today')
  await reads('Ask [@](user:bea) today') // the name comes from the person, who can change it
  await keys(' @bea')
  await page.getByRole('option', { name: 'Béa Ruiz' }).click()
  await keys('and @a')
  await expect.element(page.getByRole('option', { name: 'Ann Lee' })).toBeVisible()
  await keys('{Escape}')
  await expect.element(page.getByRole('option')).not.toBeInTheDocument()
  expect(onLeave).not.toHaveBeenCalled()
  await reads('Ask [@](user:bea) today [@](user:bea) and @a')
})

test('Ctrl and Enter send, Esc leaves, and an untouched text stays letter for letter', async () => {
  const text = '* one\n* __two__\n\n\n'
  await write(text)
  expect(writer.current!.read()).toBe(text)
  await keys('{Control>}{Enter}{/Control}')
  expect(onSend).toHaveBeenCalledOnce()
  await keys('{Escape}')
  expect(onLeave).toHaveBeenCalledOnce()
  expect(writer.current!.read()).toBe(text)
  await keys('!')
  await reads('- one\n- **two!**')
  expect(onChange).toHaveBeenCalled()
})

const id = '0198f3c1-7a52-7d10-9c1e-5b1f3d7a2f10'
/** What somebody has copied. */
const pasted = (texts: Record<string, string>, ...files: File[]) => {
  const clipboardData = new DataTransfer()
  for (const [type, text] of Object.entries(texts)) clipboardData.setData(type, text)
  for (const file of files) clipboardData.items.add(file)
  const paste = new ClipboardEvent('paste', { bubbles: true, cancelable: true })
  Object.defineProperty(paste, 'clipboardData', { value: clipboardData }) // Firefox may leave out what the constructor gets
  page.getByRole('textbox').element().dispatchEvent(paste)
}

test('files that are pasted go to the caller, and come into the text when they have arrived', async () => {
  await write('One')
  const file = new File(['x'], 'lamp.png', { type: 'image/png' })
  pasted({}, file)
  expect(onFiles).toHaveBeenCalledExactlyOnceWith([file])
  writer.current!.insert({ id, name: 'la[m]p.png', isPicture: true })
  await reads(`One![la\\[m\\]p.png](file:${id})`)
  await expect.poll(() => document.querySelector<HTMLImageElement>('[data-text] img')?.src).toBe(dot)
  await keys('and')
  writer.current!.insert({ id, name: 'plan.pdf', isPicture: false })
  await reads(`One![la\\[m\\]p.png](file:${id}) and[plan.pdf](file:${id})`)
  expect(onChange).toHaveBeenCalled()
})

test('a text from Word is a text, although a picture of it comes along', async () => {
  await write()
  pasted({ 'text/plain': 'Lamps', 'text/html': '<b>Lamps</b>' }, new File(['x'], 'image.png', { type: 'image/png' }))
  await reads('**Lamps**')
  expect(onFiles).not.toHaveBeenCalled()
})
