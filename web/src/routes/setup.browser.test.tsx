import { QueryClientProvider } from '@tanstack/react-query'
import { afterEach, expect, test, vi } from 'vitest'
import { page, userEvent } from 'vitest/browser'
import { createClient } from '../api/client'
import { showAt } from '../show'
import { Messages } from '../ui/messages'
import { Setup } from './Setup'

vi.mock('../api/link', () => ({ useLink: () => 'secret' }))
afterEach(() => vi.restoreAllMocks())

const button = (name: string) => page.getByRole('button', { name, exact: true })
const password = 'seven quiet harbours'
const headers = { 'Taskpro-Request-Id': 'r1' }

test('what the server finds wrong in the first step is shown there, and nothing typed is lost', async () => {
  const sent = vi.spyOn(window, 'fetch').mockImplementation(async (address, init) => {
    if (init?.method !== 'POST') return Response.json(String(address).endsWith('/setup') ? { open: true } : { name: 'Depot' }, { headers })
    const errors = [{ field: 'password', code: 'personal', message: 'This contains your name' }]
    return Response.json({ code: 'validation_failed', errors }, { status: 422, headers: { ...headers, 'Content-Type': 'application/problem+json' } })
  })
  const client = createClient()
  showAt('/setup', () => (
    <QueryClientProvider client={client}>
      <Setup />
      <Messages />
    </QueryClientProvider>
  ))
  await page.getByLabelText('Your name').fill('Ann Lee')
  await page.getByLabelText('Mail address').fill('ann@example')
  await page.getByLabelText('Password').fill('short')
  await userEvent.keyboard('{Enter}')
  await expect.element(page.getByLabelText('Mail address')).toHaveFocus()
  await expect.element(page.getByLabelText('Mail address')).toHaveAccessibleDescription('This is not a mail address. It looks like ann@example.com.')
  await expect.element(page.getByText('Use at least 15 characters')).toBeVisible()
  await page.getByLabelText('Mail address').fill('ann@example.com')
  await page.getByLabelText('Password').fill(password)
  await userEvent.keyboard('{Enter}')
  await expect.element(page.getByLabelText('Name of the workspace')).toHaveFocus()
  await userEvent.keyboard('Blue Door')
  await expect.element(page.getByLabelText('Part of the address')).toHaveValue('blue-door')
  // The browser's "Back" and "Forward" change the step, and their history has nothing that was typed.
  expect(JSON.stringify(history.state)).not.toMatch(/secret|seven|Ann|Blue/)
  history.back()
  await expect.element(page.getByLabelText('Your name')).toHaveFocus()
  await expect.element(page.getByLabelText('Your name')).toHaveValue('Ann Lee')
  history.forward()
  await expect.element(page.getByLabelText('Name of the workspace')).toHaveValue('Blue Door')
  await button('Set up Taskpro').click()
  await expect.element(page.getByLabelText('Password')).toHaveFocus()
  await expect.element(page.getByText('This contains your name')).toBeVisible()
  await expect.element(page.getByLabelText('Your name')).toHaveValue('Ann Lee')
  const body = JSON.parse(String(sent.mock.calls.find(c => c[1]?.method === 'POST')![1]!.body))
  expect(body).toEqual({ token: 'secret', name: 'Ann Lee', email: 'ann@example.com', password, workspace: { name: 'Blue Door', slug: 'blue-door' } })
})

test('the page says nothing about the server before it knows, and asks again', async () => {
  let answer: (answer: Response) => void = () => {}
  const asked = vi.spyOn(window, 'fetch').mockImplementation(address =>
    String(address).endsWith('/setup') ? new Promise(done => (answer = done)) : Promise.resolve(Response.json({ name: 'Depot' }, { headers })),
  )
  const client = createClient()
  showAt('/setup', () => (
    <QueryClientProvider client={client}>
      <Setup />
    </QueryClientProvider>
  ))
  await expect.element(page.getByText('Loading')).toBeInTheDocument()
  expect(page.getByLabelText('Your name').elements()).toHaveLength(0)
  await expect.poll(() => asked).toHaveBeenCalled()
  answer(Response.json({ code: 'internal' }, { status: 500, headers: { ...headers, 'Content-Type': 'application/problem+json' } }))
  await expect.element(page.getByText('The set-up could not be loaded')).toBeVisible()
  await button('Try again').click()
  await expect.element(page.getByText('Loading')).toBeInTheDocument()
  answer(Response.json({ open: false }, { headers }))
  await expect.element(page.getByText('This server is set up already.')).toBeVisible()
})
