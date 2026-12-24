import { createRootRoute, createRoute, createRouter, lazyRouteComponent, notFound, redirect } from '@tanstack/react-router'
import { FormattedMessage } from 'react-intl'
import { Reason } from '../api/Reason'
import type { Filters } from '../features/board/Board'
import { Failed } from '../ui/Failed'
import { Missing } from '../ui/Missing'
import { Root } from './Root'
import { Workspace } from './Workspace'

// The pages of the prototype show invented data, so they are only in the development server, never in what is delivered.
const isPrototype = import.meta.env.DEV

const root = createRootRoute({
  component: Root,
  notFoundComponent: () => (
    <main>
      <Missing />
    </main>
  ),
})

const start = createRoute({
  getParentRoute: () => root,
  path: '/',
  beforeLoad: () => {
    if (!isPrototype) throw notFound()
    throw redirect({ to: '/w/$slug', params: { slug: 'depot' } })
  },
})

const workspace = createRoute({
  getParentRoute: () => root,
  path: '/w/$slug',
  validateSearch: (search): { task?: string } => ({ task: typeof search.task === 'string' ? search.task : undefined }),
  component: isPrototype ? lazyRouteComponent(() => import('../demo/Workspace'), 'DemoWorkspace') : Workspace,
})

const text = (value: unknown) => (typeof value === 'string' ? value : undefined)

const prototype = () => {
  const myWork = createRoute({
    getParentRoute: () => workspace,
    path: '/',
    component: lazyRouteComponent(() => import('../features/tasks/MyWork'), 'MyWork'),
  })
  const board = createRoute({
    getParentRoute: () => workspace,
    path: '/p/$project',
    validateSearch: (search): Filters => ({
      assignee: text(search.assignee),
      label: text(search.label),
      due: search.due === 'late' || search.due === 'week' ? search.due : undefined,
    }),
    beforeLoad: async ({ params }) => {
      const { projects } = await import('../demo/tasks')
      if (!Object.hasOwn(projects, params.project)) throw notFound()
    },
    component: lazyRouteComponent(() => import('../features/board/Board'), 'Board'),
  })
  const people = createRoute({
    getParentRoute: () => workspace,
    path: '/settings/people',
    component: lazyRouteComponent(() => import('../features/people/People'), 'People'),
  })
  const phone = createRoute({
    getParentRoute: () => root,
    path: '/phone',
    component: lazyRouteComponent(() => import('../features/phone/PhoneScreen'), 'PhoneScreen'),
  })
  return { ofWorkspace: [myWork, board, people] as const, phone }
}
type Prototype = ReturnType<typeof prototype>
const { ofWorkspace, phone } = isPrototype ? prototype() : ({ ofWorkspace: [], phone: [] } as unknown as Prototype)

export const router = createRouter({
  routeTree: root.addChildren([start, workspace.addChildren(ofWorkspace), phone]),
  defaultNotFoundComponent: Missing,
  defaultErrorComponent: ({ error, reset }) => (
    <Failed what={<FormattedMessage id="fault.page" />} onRetry={reset}>
      <Reason fault={error} />
    </Failed>
  ),
})

declare module '@tanstack/react-router' {
  interface Register {
    router: typeof router
  }
}
