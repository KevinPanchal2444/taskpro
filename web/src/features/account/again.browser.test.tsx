import { QueryClientProvider } from '@tanstack/react-query'
import { afterEach, expect, test, vi } from 'vitest'
import { page, userEvent } from 'vitest/browser'
import { ask, recognise } from '../../api/ask'
import { createClient } from '../../api/client'
import type { ProfileBody } from '../../api/gen/types'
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

test('what was on its way with the token from before a confirmation goes again, and only for the person of the page', async () => {
  const headers = { 'Taskpro-Request-Id': 'r1', 'Content-Type': 'application/problem+json' }
  const people: (string | null)[] = []
  let hasNewToken = false
  vi.spyOn(window, 'fetch').mockImplementation(async (_, init) => {
    people.push((init!.headers as Headers).get('Taskpro-Person'))
    // The answer with the new token can come a little after the refusal.
    setTimeout(() => (hasNewToken = true), 250)
    if (!hasNewToken) return Response.json({ code: 'not_signed_in' }, { status: 401, headers })
    return new Response(null, { status: 204, headers })
  })
  show(
    <QueryClientProvider client={createClient()}>
      <Again />
    </QueryClientProvider>,
  )
  await recognise({ id: 'ann' } as ProfileBody)
  await ask('DELETE /me/sessions')
  hasNewToken = false
  await ask('GET /me')
  await ask('GET /me/sessions') // the only question without a person is who is signed in
  expect(people).toEqual(['ann', 'ann', null, null, 'ann'])
  expect(page.getByRole('dialog').elements()).toEqual([])
})
