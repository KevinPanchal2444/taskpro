import { createMemoryHistory, createRootRoute, createRoute, createRouter, RouterProvider } from '@tanstack/react-router'
import { QueryClientProvider } from '@tanstack/react-query'
import { afterEach, expect, test, vi } from 'vitest'
import { page } from 'vitest/browser'
import { router } from '.'
import { createClient } from '../api/client'
import { RequestFault } from '../api/request'
import { HeadButton, PageHead } from '../features/navigation'
import { show, showAt } from '../show'
import { TextField } from '../ui/fields'
import { say } from '../ui/messages'
import { PageFault } from './PageFault'

afterEach(() => page.viewport(1280, 800))

test('messages are seen on every page, and an address that leads nowhere has one heading and one main part', async () => {
  router.update({ ...router.options, history: createMemoryHistory({ initialEntries: ['/nowhere'] }) } as never)
  show(
    <QueryClientProvider client={createClient()}>
      <RouterProvider router={router} />
    </QueryClientProvider>,
  )
  await expect.element(page.getByRole('heading', { level: 1 })).toHaveTextContent('This page does not exist, or you may not see it')
  expect(document.querySelectorAll('h1, main')).toHaveLength(2)
  expect(document.title).toBe('This page does not exist, or you may not see it - Taskpro')
  say('Saved')
  await expect.element(page.getByText('Saved')).toBeVisible()
})

test('a page that failed is loaded again by its button', async () => {
  vi.spyOn(console, 'error').mockImplementation(() => {})
  const load = vi.fn(async () => 'Here it is')
  load.mockRejectedValueOnce(new Error()).mockRejectedValueOnce(new RequestFault('busy', 503, '0198f3c1'))
  const root = createRootRoute()
  const home = createRoute({ getParentRoute: () => root, path: '/', loader: load, component: () => <p>{home.useLoaderData()}</p> })
  const small = createRouter({ routeTree: root.addChildren([home]), history: createMemoryHistory(), defaultErrorComponent: PageFault })
  show(<RouterProvider router={small as never} />)
  const again = page.getByRole('button', { name: 'Try again' })
  await again.click()
  await expect.poll(() => load.mock.calls.length).toBe(2)
  await expect.element(page.getByText('Request 0198f3c1')).toBeVisible()
  await again.click()
  await expect.element(page.getByText('Here it is')).toBeVisible()
})

test('the main button of a page covers no field when the page is enlarged four times', async () => {
  await page.viewport(320, 256)
  showAt('/', () => (
    <main>
      <PageHead title="People" person="Asha Rao">
        <HeadButton icon="plus">Invite people</HeadButton>
      </PageHead>
      <TextField label="Name" />
    </main>
  ))
  const main = page.getByRole('button', { name: 'Invite people' })
  await expect.element(main).toBeVisible()
  expect(getComputedStyle(main.element()).position).toBe('relative')
  await page.viewport(375, 700)
  expect(getComputedStyle(main.element()).position).toBe('fixed')
})
