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
const headers = { 'Taskpro-Request-Id': 'r1' }

test('what the server finds wrong in the first step is shown there, and nothing typed is lost', async () => {
  const sent = vi.spyOn(window, 'fetch').mockImplementation(async (address, init) => {
    if (init?.method !== 'POST') return Response.json(String(address).endsWith('/setup') ? { open: true } : { name: 'Depot' }, { headers })
    const errors = [{ field: 'password', code: 'too_short', message: 'Use at least 15 characters' }]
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
  await page.getByLabelText('Mail address').fill('ann@example.com')
  await page.getByLabelText('Password').fill('short')
  await userEvent.keyboard('{Enter}')
  await expect.element(page.getByLabelText('Name of the workspace')).toHaveFocus()
  await userEvent.keyboard('Blue Door')
  await expect.element(page.getByLabelText('Part of the address')).toHaveValue('blue-door')
  await button('Set up Taskpro').click()
  await expect.element(page.getByLabelText('Password')).toHaveFocus()
  await expect.element(page.getByText('Use at least 15 characters')).toBeVisible()
  await expect.element(page.getByLabelText('Your name')).toHaveValue('Ann Lee')
  const body = JSON.parse(String(sent.mock.calls.find(c => c[1]?.method === 'POST')![1]!.body))
  expect(body).toEqual({ token: 'secret', name: 'Ann Lee', email: 'ann@example.com', password: 'short', workspace: { name: 'Blue Door', slug: 'blue-door' } })
})
