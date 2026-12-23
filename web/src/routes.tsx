import { createRootRoute, createRoute, createRouter, Link, notFound, Outlet, redirect } from '@tanstack/react-router'
import { labels, projects, team } from './demo/tasks'
import { Board, type Filters } from './features/board/Board'
import { Frame } from './features/navigation/Frame'
import { People } from './features/people/People'
import { PhoneScreen } from './features/phone/PhoneScreen'
import { MyWork } from './features/tasks/MyWork'

const NotFound = () => (
  <main className="stage">
    <div>
      <h1>This page does not exist, or you may not see it</h1>
      <p>Ask the person who sent you the link.</p>
      <Link className="button" to="/w/$slug" params={{ slug: 'depot' }}>
        Go to My work
      </Link>
    </div>
  </main>
)

const root = createRootRoute({ component: Outlet, notFoundComponent: NotFound })

const start = createRoute({
  getParentRoute: () => root,
  path: '/',
  beforeLoad: () => {
    throw redirect({ to: '/w/$slug', params: { slug: 'depot' } })
  },
})

const workspace = createRoute({
  getParentRoute: () => root,
  path: '/w/$slug',
  validateSearch: (search): { task?: string } => ({ task: typeof search.task === 'string' ? search.task : undefined }),
  component: Frame,
})

const myWork = createRoute({ getParentRoute: () => workspace, path: '/', component: MyWork })

const oneOf = <T extends string>(value: unknown, known: readonly T[]) => known.find(k => k === value)
const board = createRoute({
  getParentRoute: () => workspace,
  path: '/p/$project',
  validateSearch: (search): Filters => ({
    assignee: oneOf(search.assignee, team),
    label: oneOf(search.label, Object.keys(labels)),
    due: oneOf(search.due, ['late', 'week'] as const),
  }),
  beforeLoad: ({ params }) => {
    if (!Object.hasOwn(projects, params.project)) throw notFound()
  },
  component: Board,
})

const people = createRoute({ getParentRoute: () => workspace, path: '/settings/people', component: People })
const phone = createRoute({ getParentRoute: () => root, path: '/phone', component: PhoneScreen })

export const router = createRouter({ routeTree: root.addChildren([start, workspace.addChildren([myWork, board, people]), phone]) })

declare module '@tanstack/react-router' {
  interface Register {
    router: typeof router
  }
}
