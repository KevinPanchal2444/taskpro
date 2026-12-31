import { useLocation } from '@tanstack/react-router'
import { onlineManager, QueryClientProvider, useMutation, useSuspenseQuery } from '@tanstack/react-query'
import { useState } from 'react'
import { beforeEach, expect, test, vi } from 'vitest'
import { page, userEvent } from 'vitest/browser'
import { show, showAt } from '../show'
import { Dialog } from '../ui/Dialog'
import { Choices, TextField, TickBox } from '../ui/fields'
import { Messages } from '../ui/messages'
import { Area } from './Area'
import { createClient } from './client'
import { useConnected } from './connection'
import { fieldOf, Form, useFields } from './Form'
import { Reason } from './Reason'
import { RequestFault } from './request'
import { useChange } from './useChange'

const button = (name: string) => page.getByRole('button', { name })
beforeEach(() => onlineManager.setOnline(true))

/** A part of a page that shows what `load` gives. */
function People({ load }: { load: () => Promise<string> }) {
  return <p>{useSuspenseQuery({ queryKey: ['people'], queryFn: load }).data}</p>
}

test('a part that fails says why and can try again, and the rest stays', async () => {
  vi.spyOn(console, 'error').mockImplementation(() => {})
  const load = vi.fn(async () => 'Asha and Tom')
  load.mockRejectedValueOnce(new RequestFault('internal', 500, '0198f3c1')).mockRejectedValueOnce(new RequestFault('internal', 500, '0198f3c2'))
  const client = createClient()
  showAt('/', () => (
    <QueryClientProvider client={client}>
      <main tabIndex={-1}>
        <h1>People</h1>
        <Area failed="The people could not be loaded">
          <People load={load} />
        </Area>
      </main>
    </QueryClientProvider>
  ))
  await expect.element(page.getByRole('alert')).toMatchTextContent('The people could not be loaded')
  await expect.element(page.getByText('Request 0198f3c1')).toBeVisible()
  await expect.element(page.getByRole('heading', { name: 'People' })).toBeVisible()
  expect(load).toHaveBeenCalledOnce()
  await button('Try again').click()
  await expect.element(page.getByText('Request 0198f3c2')).toBeVisible()
  await expect.element(page.getByRole('main')).toHaveFocus()
  await button('Try again').click()
  await expect.element(page.getByText('Asha and Tom')).toBeVisible()
})

test('what one page could not load says nothing about the next one', async () => {
  vi.spyOn(console, 'error').mockImplementation(() => {})
  const client = createClient()
  const Person = () => {
    const { pathname } = useLocation()
    const load = async () => {
      if (pathname === '/1') throw new RequestFault('not_found', 404, 'r1')
      return 'Person 2'
    }
    return <p>{useSuspenseQuery({ queryKey: [pathname], queryFn: load }).data}</p>
  }
  const history = showAt('/1', () => (
    <QueryClientProvider client={client}>
      <Area failed="The person could not be loaded">
        <Person />
      </Area>
    </QueryClientProvider>
  ))
  await expect.element(page.getByRole('heading', { name: 'This page does not exist, or you may not see it' })).toBeVisible()
  history.push('/2')
  await expect.element(page.getByText('Person 2')).toBeVisible()
})

test('grey lines appear only after 300 ms', async () => {
  const client = createClient()
  showAt('/', () => (
    <QueryClientProvider client={client}>
      <Area failed="">
        <People load={() => new Promise(() => {})} />
      </Area>
    </QueryClientProvider>
  ))
  await expect.poll(() => document.querySelector('[data-loading]')).toBeTruthy()
  const lines = document.querySelector('[data-loading]')!
  const [appear] = lines.getAnimations()
  appear!.pause()
  const visible = (time: number) => {
    appear!.currentTime = time
    return getComputedStyle(lines).opacity
  }
  expect([visible(299), visible(301)]).toEqual(['0', '1'])
})

test('a change that fails without a word of its own is told', async () => {
  function Leave() {
    const leave = useMutation({ mutationFn: () => Promise.reject(new RequestFault('no_answer')) })
    return <button onClick={() => leave.mutate()}>Leave</button>
  }
  show(
    <QueryClientProvider client={createClient()}>
      <Leave />
      <Messages />
    </QueryClientProvider>,
  )
  await button('Leave').click()
  await expect.element(page.getByText('No clear answer came back, so nobody knows whether this was saved.', { exact: false })).toBeVisible()
})

test('a normal situation is told in its own words, and an unknown one as what it is', async () => {
  const said = async (fault: RequestFault, text: string) => {
    show(<Reason fault={fault} />)
    await expect.element(page.getByText(text, { exact: false })).toBeVisible()
  }
  await said(new RequestFault('last_owner', 409, 'r1'), 'The workspace would have no owner.')
  await said(new RequestFault('internal', 500, '0198f3c1'), 'The server reported a fault. Give this number to your administrator: 0198f3c1')
  await said(new RequestFault('too_many_requests', 429, 'r1', [], 60), 'Too many tries. Wait 60 seconds, then try again.')
  await said(new RequestFault('too_many_requests', 429, 'r1', [], 841), 'Too many tries. Wait 15 minutes, then try again.')
  await said(new RequestFault('made_later', 400, '0198f3c1'), 'The server did not do this. Give this number to your administrator: 0198f3c1')
})

function Profile({ onSend }: { onSend: (values: object) => Promise<unknown> }) {
  const form = useFields({ name: '', address: '' })
  const { errors } = form.formState
  const required = (value: string) => !!value || 'Write something here'
  return (
    <Form form={form} onSend={onSend} action="Save profile">
      <TextField label="Name" help="As colleagues know you" wrong={errors.name?.message} {...form.register('name', { validate: required })} />
      <TextField label="Address" wrong={errors.address?.message} {...form.register('address', { validate: required })} />
    </Form>
  )
}

test('a form shows what is wrong below the fields and goes to the first one', async () => {
  const send = vi.fn(async () => {})
  show(<Profile onSend={send} />)
  const name = page.getByLabelText('Name')
  const address = page.getByLabelText('Address')
  await expect.element(name).toHaveAccessibleDescription('As colleagues know you')
  await name.click()
  await userEvent.keyboard('a{Backspace}')
  expect(name.element().getAttribute('aria-invalid')).toBe(null) // not while typing
  await userEvent.keyboard('{Tab}')
  await expect.element(name).toHaveAccessibleDescription('Write something here')

  await expect.element(button('Save profile')).toBeEnabled()
  await button('Save profile').click()
  await expect.element(name).toHaveFocus()
  await expect.element(address).toHaveAccessibleDescription('Write something here')
  expect(send).not.toHaveBeenCalled()

  // The server finds more, and names the fields in another order.
  await name.fill('Asha')
  await address.fill('asha')
  const field = (field: string, message: string) => ({ field, code: 'x', message })
  send.mockRejectedValueOnce(new RequestFault('validation_failed', 422, '', [field('address', 'Taken'), field('name', 'Too short')]))
  await button('Save profile').click()
  await expect.element(address).toHaveAccessibleDescription('Taken')
  await expect.element(name).toHaveFocus()

  // Any other fault stands above the buttons, and what was typed is still there.
  await name.fill('Asha Rao')
  await address.fill('asha@riverside.example')
  send.mockRejectedValueOnce(new RequestFault('too_many_requests', 429, '', [], 30))
  await button('Save profile').click()
  await expect.element(page.getByRole('alert')).toHaveTextContent('Too many tries. Wait 30 seconds, then try again.')
  await button('Save profile').click()
  await expect.poll(() => send).toHaveBeenLastCalledWith({ name: 'Asha Rao', address: 'asha@riverside.example' })
  await expect.element(page.getByRole('alert')).toHaveTextContent('')
})

test('a second press on a dialog that fades out sends nothing again', async () => {
  const send = vi.fn(async () => {})
  function View() {
    const [isOpen, setOpen] = useState(true)
    const form = useFields({ name: 'Mine' })
    return (
      <Dialog title="View" open={isOpen} onClose={() => setOpen(false)}>
        <Form form={form} onSend={() => send().then(() => setOpen(false))} action="Save">
          <TextField label="Name" {...fieldOf(form, 'name')} />
        </Form>
      </Dialog>
    )
  }
  show(<View />)
  await button('Save').click()
  await expect.poll(() => document.querySelector('[role=dialog][data-state=closed]')).toBeTruthy()
  document.querySelector('form')!.requestSubmit()
  await expect.poll(() => document.querySelector('[role=dialog]')).toBeNull()
  expect(send).toHaveBeenCalledOnce()
})

test('what the server refused stays while the field is unchanged, goes with the first letter, and may be sent again', async () => {
  const send = vi.fn(async () => {})
  function Slug() {
    const form = useFields({ slug: '' })
    return (
      <Form form={form} onSend={send} action="Save">
        <TextField label="Slug" {...fieldOf(form, 'slug', 'Write something here')} />
      </Form>
    )
  }
  show(<Slug />)
  const slug = page.getByLabelText('Slug')
  await slug.fill('blue')
  send.mockRejectedValueOnce(new RequestFault('already_exists', 409, '', [{ field: 'slug', code: 'taken', message: 'Taken' }]))
  await button('Save').click()
  await expect.element(slug).toHaveAccessibleDescription('Taken')
  await userEvent.keyboard('{Tab}')
  await expect.element(button('Save')).toHaveFocus()
  await expect.element(slug).toHaveAccessibleDescription('Taken')
  await button('Save').click()
  await expect.poll(() => send).toHaveBeenCalledTimes(2)
  await expect.element(slug).toHaveAccessibleDescription('')

  send.mockRejectedValueOnce(new RequestFault('already_exists', 409, '', [{ field: 'slug', code: 'taken', message: 'Taken' }]))
  await button('Save').click()
  await expect.element(slug).toHaveFocus()
  await userEvent.keyboard('2')
  await expect.element(slug).toHaveAccessibleDescription('')
})

test('a form that broke can be sent again', async () => {
  const errors = vi.fn((e: PromiseRejectionEvent) => e.preventDefault())
  addEventListener('unhandledrejection', errors, { once: true })
  const send = vi.fn(async () => {})
  function Broken() {
    const form = useFields({ name: '' })
    const rule = vi.fn(() => undefined).mockImplementationOnce(() => {
      throw new Error('a mistake in a rule')
    })
    const [first] = useState(() => rule)
    return (
      <Form form={form} onSend={send} action="Save">
        <TextField label="Name" {...fieldOf(form, 'name', first)} />
      </Form>
    )
  }
  show(<Broken />)
  await button('Save').click()
  await expect.poll(() => errors).toHaveBeenCalled()
  await button('Save').click()
  await expect.poll(() => send).toHaveBeenCalledOnce()
})

test('a form is sent once, however often the button is pressed', async () => {
  let done = () => {}
  const send = vi.fn(() => new Promise<void>(resolve => (done = resolve)))
  show(<Profile onSend={send} />)
  await page.getByLabelText('Name').fill('Asha')
  await page.getByLabelText('Address').fill('a')
  await userEvent.keyboard('{Enter}')
  await expect.element(button('Save profile')).toHaveAttribute('aria-busy', 'true')
  await userEvent.keyboard('{Enter}{Enter}')
  expect(send).toHaveBeenCalledOnce()
  done()
  await expect.element(button('Save profile')).not.toHaveAttribute('aria-busy')
})

const wrong = (field: string, message: string) => ({ field, code: 'x', message })

test('every fault of a field is shown: at the field if it can be seen, else above the buttons', async () => {
  function Invite() {
    const form = useFields({ role: '', agree: false, address: { city: '' }, plan: 'free' })
    const { errors } = form.formState
    const choices = [{ value: 'guest', name: 'Guest', help: 'Sees little' }]
    const send = async () => {
      const fields = [wrong('role', 'Role?'), wrong('agree', 'Agree?'), wrong('address.city', 'City?'), wrong('plan', 'Plan?'), wrong('made.up', 'Else?')]
      throw new RequestFault('validation_failed', 422, 'r1', fields)
    }
    return (
      <Form form={form} onSend={send} action="Send">
        <Choices label="Role" choices={choices} wrong={errors.role?.message} {...form.register('role')} />
        <TickBox label="Agree" wrong={errors.agree?.message} {...form.register('agree')} />
        <TextField label="City" wrong={errors.address?.city?.message} {...form.register('address.city')} />
      </Form>
    )
  }
  show(<Invite />)
  await button('Send').click()
  await expect.element(page.getByLabelText('Guest')).toHaveAccessibleDescription('Sees little Role?')
  await expect.element(page.getByLabelText('Guest')).toHaveFocus()
  await expect.element(page.getByLabelText('Agree')).toHaveAccessibleDescription('Agree?')
  await expect.element(page.getByLabelText('City')).toHaveAccessibleDescription('City?')
  await expect.element(page.getByRole('alert')).toHaveTextContent('Plan? Else?')
})

test('a fault is told once by the form, and as a message to whoever has left it', async () => {
  let fail: (fault: Error) => void = () => {}
  function Editing() {
    const [open, setOpen] = useState(true)
    const change = useChange({ mutationFn: () => new Promise<void>((_, no) => (fail = no)) })
    const form = useFields({ name: '' })
    if (!open) return null
    return (
      <Form form={form} onSend={() => change.mutateAsync()} onCancel={() => setOpen(false)} action="Save">
        <TextField label="Name" {...form.register('name')} />
      </Form>
    )
  }
  show(
    <QueryClientProvider client={createClient()}>
      <Editing />
      <Messages />
    </QueryClientProvider>,
  )
  const text = 'Somebody else changed this in the meantime.'
  const notes = () => document.querySelector('[data-messages]')!.textContent
  const conflict = () => fail(new RequestFault('conflict', 409, 'r1'))
  await button('Save').click()
  await expect.element(button('Save')).toHaveAttribute('aria-busy', 'true')
  conflict()
  await expect.element(page.getByText(text, { exact: false })).toBeVisible()
  expect(notes()).not.toContain(text)

  await button('Save').click()
  await expect.element(button('Save')).toHaveAttribute('aria-busy', 'true')
  await button('Cancel').click()
  conflict()
  await expect.poll(notes).toContain(text)
})

test('what the browser says about its network is only a reason to ask the server', async () => {
  const asked = vi.spyOn(window, 'fetch').mockImplementation(async () => new Response('{}', { headers: { 'Taskpro-Request-Id': 'r1' } }))
  const State = () => <p>{useConnected() ? 'there' : 'gone'}</p>
  show(<State />)
  await expect.element(page.getByText('there')).toBeVisible()
  await expect.poll(() => onlineManager.hasListeners()).toBe(true) // a moment after it is drawn
  dispatchEvent(new Event('offline'))
  await expect.poll(() => asked).toHaveBeenCalledOnce()
  await new Promise(done => setTimeout(done, 50)) // until the answer is read
  await expect.element(page.getByText('there')).toBeVisible()
  asked.mockRejectedValue(new TypeError())
  dispatchEvent(new Event('online'))
  await expect.element(page.getByText('gone')).toBeVisible()
  dispatchEvent(new Event('online'))
  await expect.poll(() => asked).toHaveBeenCalledTimes(3)
  await expect.element(page.getByText('gone')).toBeVisible()
  asked.mockRestore()
})

test('the server is asked every five seconds until it answers again', async () => {
  const asked = vi
    .spyOn(window, 'fetch')
    .mockRejectedValueOnce(new TypeError())
    .mockResolvedValueOnce(new Response(null, { status: 502 }))
  // Busy, but it is our server that says so.
  const busy = { status: 503, headers: { 'Content-Type': 'application/problem+json', 'Taskpro-Request-Id': 'r1' } }
  asked.mockImplementation(async () => new Response('{"code":"busy"}', busy))
  const State = () => <p>{useConnected() ? 'there' : 'gone'}</p>
  onlineManager.setOnline(false)
  vi.useFakeTimers({ toFake: ['setInterval', 'clearInterval'] })
  try {
    show(<State />)
    await expect.element(page.getByText('gone')).toBeVisible()
    await vi.advanceTimersByTimeAsync(10_000)
    await expect.element(page.getByText('gone')).toBeVisible()
    await vi.advanceTimersByTimeAsync(5_000)
    await expect.element(page.getByText('there')).toBeVisible()
  } finally {
    vi.useRealTimers()
    asked.mockRestore()
  }
})
