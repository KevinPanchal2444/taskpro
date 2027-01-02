import { useState, type ComponentProps, type ReactElement, type SyntheticEvent } from 'react'
import { expect, test, vi } from 'vitest'
import { cdp, page, server, userEvent } from 'vitest/browser'
import { show } from '../show'
import { AppearanceSwitch } from './Appearance'
import { Button, IconButton } from './Button'
import { Dialog } from './Dialog'
import { Choices, PasswordField, TextField } from './fields'
import { ChoiceMenu } from './Menu'
import { announce, complain, Messages, say } from './messages'
import { opens } from './opens'
import { keepFocus, useKeptFocus } from './useKeptFocus'

const button = (name: string) => page.getByRole('button', { name, exact: true })
const keys = (text: string) => userEvent.keyboard(text)

function Asks() {
  const [open, setOpen] = useState(false)
  return (
    <>
      <Messages />
      <Button onClick={() => setOpen(true)}>Remove Tom</Button>
      <Dialog title="Remove Tom Becker?" open={open} onClose={() => setOpen(false)}>
        <Button>Keep</Button>
        <Button>Remove</Button>
      </Dialog>
    </>
  )
}

test('a dialog keeps the focus inside, closes with Esc and gives the focus back', async () => {
  show(<Asks />)
  await expect.element(button('Remove Tom')).toBeVisible()
  await keys('{Tab}{Enter}')
  await expect.element(button('Keep')).toHaveFocus()
  await keys('{Tab}{Tab}')
  await expect.element(button('Keep')).toHaveFocus()
  await keys('{Escape}')
  await expect.element(page.getByRole('dialog')).not.toBeInTheDocument()
  await expect.element(button('Remove Tom')).toHaveFocus()
})

test('a menu opens, jumps to a letter, chooses, and gives the focus back', async () => {
  const pick = vi.fn()
  const choices = ['Admin', 'Guest', 'Member'].map(text => ({ value: text, text }))
  show(<ChoiceMenu name="Role" trigger={<Button>Role</Button>} choices={choices} chosen="Admin" onPick={pick} />)
  await expect.element(button('Role')).toBeVisible()
  await keys('{Tab}{Enter}')
  await expect.element(page.getByRole('menuitemradio', { name: 'Admin' })).toHaveFocus()
  await keys('{ArrowDown}')
  await expect.element(page.getByRole('menuitemradio', { name: 'Guest' })).toHaveFocus()
  await keys('m')
  await expect.element(page.getByRole('menuitemradio', { name: 'Member' })).toHaveFocus()
  await keys('{Enter}')
  expect(pick).toHaveBeenCalledExactlyOnceWith('Member')
  await expect.element(button('Role')).toHaveFocus()
})

test('a lost focus goes to the heading only if nobody gives it back a moment later', async () => {
  function Page() {
    useKeptFocus()
    return (
      <main>
        <h1>Project</h1>
        <input />
        <button type="button">Title</button>
        <p />
      </main>
    )
  }
  show(<Page />)
  await expect.element(page.getByRole('heading')).toBeVisible()
  const [main, field, button, line] = ['main', 'input', 'main button', 'main p'].map(s => document.querySelector<HTMLElement>(s)!)
  const after = (ms: number) => new Promise(done => setTimeout(done, ms))
  field!.focus()
  // Something changes, and just before the look at the focus that follows, the field closes. Its button comes with the next drawing.
  line!.textContent = 'changed'
  await after(85)
  field!.remove()
  await after(40)
  if (document.activeElement === document.body) button!.focus()
  await after(300)
  expect(document.activeElement).toBe(button)
  // Nobody gives it back.
  button!.remove()
  const heading = main!.querySelector('h1')!
  await expect.poll(() => document.activeElement).toBe(heading)
  // The answer to a change came later than the news about it, which had already taken the row away. The heading gives the focus on.
  main!.append(button!)
  keepFocus('main button')
  await expect.poll(() => document.activeElement).toBe(button)
  // Whoever went on meanwhile stays there.
  main!.append(field!)
  field!.focus()
  keepFocus('main button')
  await after(100)
  expect(document.activeElement).toBe(field)
  // The row is drawn away only some time after the answer.
  field!.remove()
  await expect.poll(() => document.activeElement).toBe(button)
})

test('the appearance changes with the arrow keys', async () => {
  delete document.documentElement.dataset.theme
  show(<AppearanceSwitch />)
  await expect.element(page.getByRole('radio', { name: 'Light' })).toBeVisible()
  await keys('{Tab}')
  for (const name of ['Light', 'Dark']) {
    await keys('{ArrowRight>}') // held, as a finger does; Radix chooses only while the key is down
    await expect.element(page.getByRole('radio', { name })).toBeChecked()
    await keys('{/ArrowRight}')
  }
  await expect.poll(() => [document.documentElement.dataset.theme, localStorage.getItem('taskpro-appearance')]).toEqual(['dark', 'dark'])
  localStorage.clear()
})

test('the tooltip of a symbol appears with the keyboard as well', async () => {
  show(<IconButton icon="x" name="Close" />)
  await expect.element(button('Close')).toBeVisible()
  await keys('{Tab}')
  await expect.poll(() => document.querySelector('[data-radix-popper-content-wrapper]')?.textContent).toContain('Close')
})

test('a working button does nothing when it is pressed again, and can still be reached', async () => {
  const press = vi.fn((e: SyntheticEvent) => e.preventDefault())
  show(
    <form onSubmit={press}>
      <Button type="submit" working onClick={press}>
        Create task
      </Button>
    </form>,
  )
  await expect.element(button('Create task')).toBeEnabled()
  await keys('{Tab}{Enter} ')
  await expect.element(button('Create task')).toHaveFocus()
  expect(press).not.toHaveBeenCalled()
})

test('a password can be shown, and the field allows pasting', async () => {
  show(<PasswordField label="Password" autoComplete="current-password" />)
  const field = page.getByLabelText('Password')
  await field.fill('correct horse')
  await userEvent.tripleClick(field)
  await userEvent.copy()
  await expect.element(field).toHaveAttribute('type', 'password')
  await button('Show').click()
  await expect.element(field).toHaveAttribute('type', 'text')
  const pasted = vi.fn((e: Event) => e.defaultPrevented)
  addEventListener('paste', pasted, { once: true })
  await field.click()
  await userEvent.paste()
  expect(pasted).toHaveReturnedWith(false)
})

/** What a screen reader hears: text that comes into an area which it knew before and which nothing hides. */
function listen() {
  const heard: string[] = []
  const areas = [...document.querySelectorAll('[aria-live]')]
  const watcher = new MutationObserver(() => {
    for (const area of areas) if (area.isConnected && !area.closest('[aria-hidden="true"], [inert]') && area.textContent) heard.push(area.textContent)
  })
  for (const area of areas) watcher.observe(area, { childList: true, subtree: true, characterData: true })
  return heard
}

test('a message is seen and read out, also while a dialog is open', async () => {
  show(<Asks />)
  await button('Remove Tom').click()
  await expect.element(page.getByRole('dialog')).toBeVisible()
  const heard = listen()
  say('Tom is removed')
  await expect.element(page.getByText('Tom is removed')).toBeVisible()
  await expect.poll(() => heard).toContain('Tom is removed')
  const times = () => heard.filter(h => h === 'Position 3 of 12').length
  announce('Position 3 of 12')
  await expect.poll(times).toBe(1)
  announce('Position 3 of 12')
  await expect.poll(times).toBe(2)
})

test('a message is closed without closing the dialog, by mouse and with F6, and the focus goes back', async () => {
  show(<Asks />)
  await button('Remove Tom').click()
  await expect.element(button('Keep')).toHaveFocus()
  complain('Not saved')
  await button('Close').click()
  await expect.element(page.getByText('Not saved')).not.toBeInTheDocument()
  await expect.element(page.getByRole('dialog')).toBeVisible()
  await expect.element(button('Keep')).toHaveFocus()

  complain('Not saved')
  await expect.element(page.getByText('Not saved')).toBeVisible()
  await keys('{F6}{Tab}')
  await expect.element(button('Close')).toHaveFocus()
  await keys('{F6}')
  await expect.element(button('Keep')).toHaveFocus()
  await keys('{F6}{Tab}{Enter}')
  await expect.element(page.getByText('Not saved')).not.toBeInTheDocument()
  await expect.element(button('Keep')).toHaveFocus()
})

// Only Chromium lets a test choose the colours of the system.
test.skipIf(server.browser !== 'chromium')('where the system has its own colours, fields and buttons have an edge and a chosen role is seen', async () => {
  show(
    <>
      <Button>Save</Button>
      <TextField label="Name" />
      <Choices label="Role" choices={[{ value: 'guest', name: 'Guest', help: '' }]} />
    </>,
  )
  const forced = (value: string) => cdp().send('Emulation.setEmulatedMedia', { features: [{ name: 'forced-colors', value }] })
  await expect.element(button('Save')).toBeVisible()
  await forced('active')
  try {
    const style = (e: Element) => getComputedStyle(e)
    expect(style(button('Save').element()).borderTopWidth).toBe('1px')
    expect(style(page.getByLabelText('Name').element()).borderTopWidth).toBe('1px')
    expect(style(page.getByLabelText('Guest').element()).appearance).toBe('auto')
  } finally {
    await forced('none')
  }
})

test('short messages go after 6 seconds, 10 with an action, and wait for the pointer; faults stay until they are closed', async () => {
  show(
    <>
      <Button>Elsewhere</Button>
      <Messages />
    </>,
  )
  await button('Elsewhere').hover() // the pointer may still be where a message will come
  vi.useFakeTimers()
  try {
    const seen = () => [...document.querySelectorAll('[data-note]:not([inert]) > span')].map(e => e.textContent)
    const after = async (seconds: number) => {
      await vi.advanceTimersByTimeAsync(seconds * 1000)
      return seen()
    }
    const undo = vi.fn()
    say('First')
    say('Saved')
    expect(await after(5.9)).toEqual(['Saved'])
    expect(await after(0.3)).toEqual([])
    complain('Not saved')
    say('Task created', { name: 'Undo', run: undo })
    expect(await after(9.9)).toEqual(['Task created', 'Not saved'])
    // React takes the pointer in a moment later, and only a step of the clock waits for that.
    const over = async (type: string) => {
      document.querySelector('[data-note=message]')!.dispatchEvent(new PointerEvent(type, { bubbles: true }))
      await after(0.05)
    }
    await over('pointerover')
    expect(await after(60)).toEqual(['Task created', 'Not saved'])
    const button = document.querySelector<HTMLElement>('[data-note=message] button')!
    button.focus()
    await over('pointerout')
    expect(await after(60)).toEqual(['Task created', 'Not saved'])
    button.blur()
    expect(await after(10.1)).toEqual(['Not saved'])
    expect(await after(3600)).toEqual(['Not saved'])
    document.querySelector<HTMLElement>('[data-note=fault] button')!.click()
    expect(await after(0.3)).toEqual([])
  } finally {
    vi.useRealTimers()
  }
})

test('a menu whose script comes with the first press opens by that press, and says so if the script does not arrive', async () => {
  let isGone = true
  type Props = ComponentProps<typeof ChoiceMenu<number>> & { trigger: ReactElement }
  const Later = opens<Props>(() => (isGone ? Promise.reject(new Error('gone')) : Promise.resolve(ChoiceMenu<number>)))
  const pick = vi.fn()
  show(
    <>
      <Messages />
      <Later name="Priority" trigger={<Button>Priority</Button>} choices={[{ value: 1, text: 'Low' }, { value: 2, text: 'High' }]} chosen={1} onPick={pick} />
    </>,
  )
  await expect.element(button('Priority')).toHaveAttribute('aria-expanded', 'false')
  await keys('{Tab}{Enter}')
  await expect.element(page.getByRole('alert')).toMatchTextContent('could not be opened')
  isGone = false
  await keys('{Enter}')
  await expect.element(page.getByRole('menu', { name: 'Priority' })).toBeVisible()
  await expect.element(page.getByRole('menuitemradio', { name: 'Low' })).toHaveAttribute('aria-checked', 'true')
  await keys('{Escape}')
  await expect.element(button('Priority')).toHaveFocus()
  await button('Priority').click()
  await page.getByRole('menuitemradio', { name: 'High' }).click()
  expect(pick).toHaveBeenCalledExactlyOnceWith(2)
})
