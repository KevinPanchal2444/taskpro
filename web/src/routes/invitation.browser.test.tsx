import { QueryClientProvider } from '@tanstack/react-query'
import { afterEach, expect, test, vi } from 'vitest'
import { page } from 'vitest/browser'
import { createClient } from '../api/client'
import type { ShownInvitationBody } from '../api/gen/types'
import { showAt } from '../show'
import { Invitation } from './Invitation'

vi.mock('../api/link', () => ({ useLink: () => 'secret' }))
afterEach(() => vi.restoreAllMocks())

const headers = { 'Taskpro-Request-Id': 'r1' }
const problem = { ...headers, 'Content-Type': 'application/problem+json' }
const refusal = (code: string, field: string, message: string) =>
  Response.json({ code: 'validation_failed', errors: [{ field, code, message }] }, { status: 422, headers: problem })
const invitation: ShownInvitationBody = {
  workspace: 'Blue Door',
  invited_by: 'Ann Lee',
  role: 'admin',
  project: null,
  email: 'bob@example.com',
  signed_in_as: null,
  account_exists: false,
  confirm: false,
}

/** Shows the page with this invitation, and gives back what it sends when somebody accepts. */
function open(shown: Partial<ShownInvitationBody> | Response, answer = () => Response.json({ joined: false, needs: 'nothing', slug: '' }, { headers }), about = {}) {
  const accepted = vi.fn()
  vi.spyOn(window, 'fetch').mockImplementation(async (address, init) => {
    if (String(address).endsWith('/accept')) {
      accepted(JSON.parse(String(init!.body)))
      return answer()
    }
    if (String(address).endsWith('/show')) return shown instanceof Response ? shown.clone() : Response.json({ ...invitation, ...shown }, { headers })
    if (String(address).endsWith('/start')) return refusal('unreachable', 'provider', 'Entra ID does not answer') // or this page would go away
    return Response.json({ name: 'Taskpro', sign_in: ['password'], providers: [], ...about }, { headers })
  })
  const client = createClient()
  showAt('/invite', () => (
    <QueryClientProvider client={client}>
      <Invitation />
    </QueryClientProvider>
  ))
  return accepted
}
const button = (name: string) => page.getByRole('button', { name, exact: true })

test('an invitation that has ended shows the sentence of the server and nothing to press', async () => {
  open(refusal('used', 'token', 'This invitation was used already'))
  await expect.element(page.getByText('This invitation was used already')).toBeVisible()
  expect(page.getByRole('button').elements()).toHaveLength(0)
})

test('if another account is signed in, the person decides which one joins', async () => {
  const accepted = open({ signed_in_as: 'ann@example.com', account_exists: true })
  await expect.element(page.getByText('Ann Lee invites you to work in Blue Door as an admin.')).toBeVisible()
  await button('Join as ann@example.com').click()
  await expect.poll(() => accepted).toHaveBeenCalledWith({ account: 'signed_in', signed_in_as: 'ann@example.com', token: 'secret' })

  const other = open({ signed_in_as: 'ann@example.com', account_exists: true })
  await button('Use bob@example.com').click()
  await page.getByLabelText('Password').fill('seven quiet harbours')
  await button('Sign in and join').click()
  await expect.poll(() => other).toHaveBeenCalledWith({ account: 'password', password: 'seven quiet harbours', token: 'secret' })
})

test('with a copied link the address is proved by a mail first', async () => {
  open({ confirm: true })
  await button('Send the mail').click()
  await expect.element(page.getByRole('status')).toMatchTextContent('A mail is on its way to bob@example.com')
})

test('what the server says about the link while joining is shown', async () => {
  open({ signed_in_as: 'bob@example.com', account_exists: true }, () => refusal('cancelled', 'token', 'This invitation was cancelled'))
  await button('Join Blue Door').click()
  await expect.element(page.getByRole('alert')).toHaveTextContent('This invitation was cancelled')
})

test('names that look like HTML are shown as text', async () => {
  const name = '<img src="x" onerror="document.title = 1"><b>Door</b>'
  open({ workspace: name, invited_by: name })
  await expect.element(page.getByText(`${name} invites you to work in ${name} as an admin.`)).toBeVisible()
  expect(document.querySelectorAll('b, [onerror]')).toHaveLength(0)
})

test('where nobody has a password, a provider is the only way, and it leads back to the invitation', async () => {
  open({}, undefined, { sign_in: [], providers: [{ id: 'p', name: 'Entra ID' }] })
  await button('Sign in with Entra ID').click()
  await expect.element(page.getByText('Entra ID does not answer')).toBeVisible()
  const started = vi.mocked(window.fetch).mock.calls.find(([address]) => String(address).endsWith('/auth/oidc/p/start'))
  expect(JSON.parse(String(started![1]!.body))).toEqual({ purpose: 'sign_in', to: '/invite#secret' })
  expect(page.getByLabelText('Password').elements()).toEqual([])
})
