import { QueryClientProvider } from '@tanstack/react-query'
import { afterEach, expect, test, vi } from 'vitest'
import { page, userEvent } from 'vitest/browser'
import { ask } from '../../api/ask'
import { createClient } from '../../api/client'
import { show } from '../../show'
import { Again } from './Again'

afterEach(() => vi.restoreAllMocks())

test('two sensitive changes at once ask for the password once, and without it neither is made', async () => {
  const headers = { 'Taskpro-Request-Id': 'r1', 'Content-Type': 'application/problem+json' }
  let isConfirmed = false
  vi.spyOn(window, 'fetch').mockImplementation(async address => {
    if (String(address).endsWith('/me/confirm')) isConfirmed = true
    else if (!isConfirmed) return Response.json({ code: 'confirmation_required' }, { status: 403, headers })
    return new Response(null, { status: 204, headers })
  })
  show(
    <QueryClientProvider client={createClient()}>
      <Again />
    </QueryClientProvider>,
  )
  const both = () => Promise.allSettled([ask('DELETE /me/sessions'), ask('DELETE /me/sessions/{id}', { path: { id: 'x' } })]).then(all => all.map(r => r.status))
  const given = both()
  await expect.element(page.getByRole('dialog')).toBeVisible()
  await userEvent.keyboard('{Escape}')
  expect(await given).toEqual(['rejected', 'rejected'])

  const done = both()
  await page.getByLabelText('Password').fill('seven quiet harbours')
  await userEvent.keyboard('{Enter}')
  expect(await done).toEqual(['fulfilled', 'fulfilled'])
  await expect.element(page.getByRole('dialog')).not.toBeInTheDocument()
})
