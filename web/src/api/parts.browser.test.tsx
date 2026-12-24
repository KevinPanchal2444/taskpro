import { onlineManager, QueryClientProvider, useMutation, useSuspenseQuery } from '@tanstack/react-query'
import { beforeEach, expect, test, vi } from 'vitest'
import { page, userEvent } from 'vitest/browser'
import { show } from '../show'
import { TextField } from '../ui/fields'
import { Messages } from '../ui/messages'
import { Area } from './Area'
import { createClient } from './client'
import { useConnected } from './connection'
import { Form, useFields } from './Form'
import { Reason } from './Reason'
import { RequestFault } from './request'

const button = (name: string) => page.getByRole('button', { name })
beforeEach(() => onlineManager.setOnline(true))

/** A part of a page that shows what `load` gives. */
function People({ load }: { load: () => Promise<string> }) {
  return <p>{useSuspenseQuery({ queryKey: ['people'], queryFn: load }).data}</p>
}

test('a part that fails says why and can try again, and the rest stays', async () => {
  vi.spyOn(console, 'error').mockImplementation(() => {})
  const load = vi.fn(async () => 'Asha and Tom')
  load.mockRejectedValueOnce(new RequestFault('internal', 500, '0198f3c1'))
  show(
    <QueryClientProvider client={createClient()}>
      <h1>People</h1>
      <Area failed="The people could not be loaded">
        <People load={load} />
      </Area>
    </QueryClientProvider>,
  )
  await expect.element(page.getByText('The people could not be loaded')).toBeVisible()
  await expect.element(page.getByText('Request 0198f3c1')).toBeVisible()
  await expect.element(page.getByRole('heading', { name: 'People' })).toBeVisible()
  expect(load).toHaveBeenCalledOnce()
  await button('Try again').click()
  await expect.element(page.getByText('Asha and Tom')).toBeVisible()
})

test('grey lines appear only after 300 ms', async () => {
  show(
    <QueryClientProvider client={createClient()}>
      <Area failed="">
        <People load={() => new Promise(() => {})} />
      </Area>
    </QueryClientProvider>,
  )
  await expect.poll(() => document.querySelector('.loading')).toBeTruthy()
  const lines = document.querySelector('.loading')!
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
  await expect.element(page.getByRole('status')).toHaveTextContent('The server did not answer, so nobody knows whether this was saved.')
})

test('an answer without a number does not come from the server', async () => {
  show(<Reason fault={new RequestFault('internal', 500)} />)
  await expect.element(page.getByText('The server did not answer.')).toBeVisible()
  show(<Reason fault={new RequestFault('internal', 500, '0198f3c1')} />)
  await expect.element(page.getByText('Give this number to your administrator: 0198f3c1')).toBeVisible()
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

test('the server is asked every five seconds until it answers again', async () => {
  const asked = vi.spyOn(window, 'fetch').mockRejectedValueOnce(new TypeError()).mockResolvedValueOnce(new Response(null, { status: 502 }))
  asked.mockResolvedValue(new Response('{}'))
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
