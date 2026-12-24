import { createRootRoute, createRoute, createRouter, lazyRouteComponent, notFound, redirect, type ErrorComponentProps } from '@tanstack/react-router'
import type { ReactNode } from 'react'
import type { Filters } from '../features/board/Board'
import { Missing } from '../ui/Missing'
import { PageFault } from './PageFault'
import { Root } from './Root'
import { Start } from './Start'
import { Workspace } from './Workspace'

// The pages of the prototype show invented data, so they are only in the development server, never in what is delivered.
const isPrototype = import.meta.env.DEV

// Inside the frame of a workspace there is a `main` already.
const alone = (page: ReactNode) => (
  <main tabIndex={-1} className="min-h-0 flex-1 overflow-auto bg-sheet outline-0">
    {page}
  </main>
)
const errorComponent = (props: ErrorComponentProps) => alone(<PageFault {...props} />)

const root = createRootRoute({ component: Root, errorComponent, notFoundComponent: () => alone(<Missing />) })

const start = createRoute({
  getParentRoute: () => root,
  path: '/',
  errorComponent,
  beforeLoad: () => {
    if (isPrototype) throw redirect({ to: '/w/$slug', params: { slug: 'depot' } })
  },
  component: () => alone(<Start />),
})

const workspace = createRoute({
  getParentRoute: () => root,
  path: '/w/$slug',
  errorComponent,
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
  return { ofWorkspace: [myWork, board, people] as const, outside: [phone] as const }
}
type Prototype = ReturnType<typeof prototype>
const { ofWorkspace, outside } = isPrototype ? prototype() : ({ ofWorkspace: [], outside: [] } as unknown as Prototype)

export const router = createRouter({
  routeTree: root.addChildren([start, workspace.addChildren(ofWorkspace), ...outside]),
  defaultNotFoundComponent: Missing,
  defaultErrorComponent: PageFault,
})

declare module '@tanstack/react-router' {
  interface Register {
    router: typeof router
  }
}
