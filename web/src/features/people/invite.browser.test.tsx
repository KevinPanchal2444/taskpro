import { QueryClientProvider } from '@tanstack/react-query'
import { afterEach, expect, test, vi } from 'vitest'
import { page } from 'vitest/browser'
import { createClient } from '../../api/client'
import { show } from '../../show'
import { Invite } from './Invite'

afterEach(() => vi.restoreAllMocks())

test('wrong addresses are named before anything is sent, and links are there to copy if the server sends no mail', async () => {
  const link = 'https://tasks.example.com/invite#secret'
  const items = [
    { email: 'bob@example.com', result: 'sent', invitation: { id: 'i', email: 'bob@example.com', role: 'member', expires_at: '2030-01-01T00:00:00Z', link } },
    { email: 'eve@example.com', result: 'member', invitation: null },
  ]
  const sent = vi.spyOn(window, 'fetch').mockImplementation(async () => Response.json({ items }, { headers: { 'Taskpro-Request-Id': 'r1' } }))
  const copy = vi.spyOn(navigator.clipboard, 'writeText').mockResolvedValue()
  show(
    <QueryClientProvider client={createClient()}>
      <Invite workspaceId="w" open onClose={() => {}} />
    </QueryClientProvider>,
  )
  const addresses = page.getByLabelText('Mail addresses')
  await addresses.fill('bob@example.com, eve@, nobody')
  await page.getByRole('button', { name: 'Send invitation' }).click()
  await expect.element(addresses).toHaveFocus()
  await expect.element(addresses).toHaveAccessibleDescription('Not an address: eve@, nobody')
  expect(sent).not.toHaveBeenCalled()

  await addresses.fill('bob@example.com\neve@example.com')
  await page.getByRole('button', { name: 'Send invitation' }).click()
  await expect.element(page.getByLabelText('Link for bob@example.com', { exact: true })).toHaveValue(link)
  await expect.element(page.getByText('eve@example.com belongs to the workspace already.')).toBeVisible()
  await page.getByRole('button', { name: 'Copy the link for bob@example.com' }).click()
  expect(copy).toHaveBeenCalledWith(link)
})
