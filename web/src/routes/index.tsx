import type { QueryClient } from '@tanstack/react-query'
import {
  createRootRouteWithContext,
  createRoute,
  createRouter,
  lazyRouteComponent,
  notFound,
  Outlet,
  redirect,
  type ErrorComponentProps,
  type ParsedLocation,
} from '@tanstack/react-router'
import type { ReactNode } from 'react'
import { queries } from '../api/queries'
import { RequestFault } from '../api/request'
import type { Filters } from '../features/board/Board'
import { Loading } from '../ui/Loading'
import { Missing } from '../ui/Missing'
import { PageFault } from './PageFault'
import { loadAgain, Root } from './Root'
import { safeTarget } from './target'

// The pages of the prototype show invented data, so they are only in the development server, never in what is delivered.
const isPrototype = import.meta.env.DEV

const notLoaded = (): never => {
  throw new RequestFault('not_loaded')
}

/**
 * A page that is loaded when it is opened. If that fails, the router would load the whole page again by itself, and what is
 * typed would be lost. With a fault of our own it does not, and the person decides.
 */
const later = <Page extends Record<string, unknown>, Name extends keyof Page & string>(load: () => Promise<Page>, name: Name) =>
  lazyRouteComponent(() => load().catch(notLoaded), name)

/** The router waits 300 ms with it, so it must not wait once more. */
const Pending = () => (
  <div className="p-4 *:animate-none">
    <Loading />
  </div>
)

// Inside the frame of a workspace there is a `main` already.
const alone = (page: ReactNode) => (
  <main tabIndex={-1} className="min-h-0 flex-1 overflow-auto bg-sheet outline-0">
    {page}
  </main>
)
const around = {
  errorComponent: (props: ErrorComponentProps) => alone(<PageFault {...props} />),
  notFoundComponent: () => alone(<Missing />),
  pendingComponent: () => alone(<Pending />),
}

type Moment = { context: { client: QueryClient }; location: ParsedLocation }

/** Pages for whoever is signed in. Everybody else signs in first and then comes back. */
async function signedIn({ context: { client }, location }: Moment) {
  try {
    const [me] = await Promise.all([client.ensureQueryData(queries.me), loadAgain().catch(notLoaded)])
    return me
  } catch (e) {
    if (e instanceof RequestFault && e.code === 'not_signed_in') throw redirect({ to: '/sign-in', search: { to: location.href }, replace: true })
    throw e
  }
}

const root = createRootRouteWithContext<{ client: QueryClient }>()({ component: Root, ...around })

/** One column without the frame, on a sheet of its own. */
const entrance = createRoute({ getParentRoute: () => root, id: 'entrance', ...around, component: () => alone(<Outlet />) })

const start = createRoute({
  getParentRoute: () => entrance,
  path: '/',
  beforeLoad: async moment => {
    if (isPrototype) throw redirect({ to: '/w/depot' })
    const { workspaces } = await signedIn(moment)
    if (workspaces.length === 1) throw redirect({ to: '/w/$slug', params: { slug: workspaces[0]!.slug }, replace: true })
  },
  component: later(() => import('./Start'), 'Start'),
})

const signIn = createRoute({
  getParentRoute: () => entrance,
  path: '/sign-in',
  validateSearch: (search): { to?: string } => ({ to: typeof search.to === 'string' ? search.to : undefined }),
  beforeLoad: async ({ context: { client }, search }) => {
    // Two questions at once: is somebody signed in already, and is there anybody at all who could?
    const [me, setup] = await Promise.allSettled([client.fetchQuery(queries.me), client.fetchQuery(queries.setup)])
    if (me.status === 'fulfilled') throw redirect({ href: safeTarget(search.to), replace: true })
    if (setup.status === 'fulfilled' && setup.value.open) throw redirect({ to: '/setup', replace: true })
  },
  component: later(() => import('./SignIn'), 'SignIn'),
})
const mailed = () => import('./MailedAddress')
const entrances = [
  start,
  signIn,
  createRoute({ getParentRoute: () => entrance, path: '/setup', component: later(() => import('./Setup'), 'Setup') }),
  createRoute({ getParentRoute: () => entrance, path: '/forgot-password', component: later(() => import('./ForgotPassword'), 'ForgotPassword') }),
  createRoute({ getParentRoute: () => entrance, path: '/reset', component: later(() => import('./Reset'), 'Reset') }),
  createRoute({ getParentRoute: () => entrance, path: '/confirm-email', component: later(mailed, 'ConfirmEmail') }),
  createRoute({ getParentRoute: () => entrance, path: '/stop-email-change', component: later(mailed, 'StopEmailChange') }),
  createRoute({ getParentRoute: () => entrance, path: '/invite', component: later(() => import('./Invitation'), 'Invitation') }),
  createRoute({
    getParentRoute: () => entrance,
    path: '/w/new',
    beforeLoad: async moment => {
      if (!(await signedIn(moment)).can_create_workspaces) throw notFound()
    },
    component: later(() => import('./NewWorkspace'), 'NewWorkspace'),
  }),
] as const

const inWorkspace = () => import('./Workspace')
const workspace = createRoute({
  getParentRoute: () => root,
  path: '/w/$slug',
  ...around,
  beforeLoad: async moment => {
    const { slug } = (moment as { params: { slug: string } }).params
    const { client } = moment.context
    const isThis = (w: { slug: string }) => w.slug === slug
    // Somebody may have been invited, or the address part changed, since the profile was loaded.
    const found = (await signedIn(moment)).workspaces.find(isThis) ?? (await client.fetchQuery(queries.me)).workspaces.find(isThis)
    if (!found) throw notFound()
    // The projects stand in the navigation, and must not push the entries below them down later. Without them it is there too.
    await Promise.all([client.ensureQueryData(queries.workspace(found.id)), client.prefetchQuery(queries.projects(found.id))])
    return { workspaceId: found.id }
  },
  component: later(inWorkspace, 'Workspace'),
})
const workspacePages = [
  createRoute({ getParentRoute: () => workspace, path: '/', component: later(inWorkspace, 'WorkspaceStart') }),
  createRoute({ getParentRoute: () => workspace, path: '/projects', component: later(() => import('./Projects'), 'Projects') }),
  createRoute({ getParentRoute: () => workspace, path: '/settings/general', component: later(() => import('./WorkspaceGeneral'), 'WorkspaceGeneral') }),
  createRoute({ getParentRoute: () => workspace, path: '/settings/people', component: later(() => import('./WorkspacePeople'), 'WorkspacePeople') }),
] as const

const inProject = () => import('./Project')
const project = createRoute({
  getParentRoute: () => workspace,
  path: '/p/$key',
  beforeLoad: async ({ context: { client, workspaceId }, params: { key } }) => {
    const isThis = (p: { key: string }) => p.key === key
    const { queryKey } = queries.projects(workspaceId)
    // It may be new, or archived. In both cases the list that is here already does not have it.
    const found =
      client.getQueryData(queryKey)?.find(isThis) ??
      (await client.fetchQuery({ ...queries.projects(workspaceId), staleTime: 0 })).find(isThis) ??
      (await client.fetchQuery(queries.projectsPutAway(workspaceId, 'archived'))).find(isThis)
    if (!found) throw notFound()
    await client.ensureQueryData(queries.project(workspaceId, found.id))
    return { projectId: found.id }
  },
  component: later(inProject, 'Project'),
})
const projectPages = [
  createRoute({ getParentRoute: () => project, path: '/', component: later(inProject, 'ProjectStart') }),
  createRoute({ getParentRoute: () => project, path: '/settings/general', component: later(() => import('./ProjectGeneral'), 'ProjectGeneral') }),
  createRoute({ getParentRoute: () => project, path: '/settings/people', component: later(() => import('./ProjectPeople'), 'ProjectPeople') }),
  createRoute({ getParentRoute: () => project, path: '/settings/statuses', component: later(() => import('./ProjectStatuses'), 'ProjectStatuses') }),
] as const

const account = createRoute({
  getParentRoute: () => root,
  path: '/account',
  ...around,
  beforeLoad: async moment => void (await signedIn(moment)),
  component: later(() => import('./Account'), 'Account'),
})
const accountPages = [
  createRoute({
    getParentRoute: () => account,
    path: '/',
    beforeLoad: () => {
      throw redirect({ to: '/account/profile', replace: true })
    },
  }),
  createRoute({ getParentRoute: () => account, path: '/profile', component: later(() => import('../features/account/Profile'), 'Profile') }),
  createRoute({ getParentRoute: () => account, path: '/security', component: later(() => import('../features/account/Security'), 'Security') }),
  createRoute({ getParentRoute: () => account, path: '/sessions', component: later(() => import('../features/account/Sessions'), 'Sessions') }),
] as const

const text = (value: unknown) => (typeof value === 'string' ? value : undefined)

const prototype = () => {
  const depot = createRoute({
    getParentRoute: () => root,
    path: '/w/depot',
    ...around,
    validateSearch: (search): { task?: string } => ({ task: text(search.task) }),
    component: later(() => import('../demo/Workspace'), 'DemoWorkspace'),
  })
  const myWork = createRoute({ getParentRoute: () => depot, path: '/', component: later(() => import('../features/tasks/MyWork'), 'MyWork') })
  const board = createRoute({
    getParentRoute: () => depot,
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
    component: later(() => import('../features/board/Board'), 'Board'),
  })
  const people = createRoute({ getParentRoute: () => depot, path: '/settings/people', component: later(() => import('../demo/PeoplePage'), 'People') })
  const phone = createRoute({ getParentRoute: () => root, path: '/phone', component: later(() => import('../features/phone/PhoneScreen'), 'PhoneScreen') })
  return [depot.addChildren([myWork, board, people]), phone] as const
}
const demo = isPrototype ? prototype() : ([] as unknown as ReturnType<typeof prototype>)

export const router = createRouter({
  routeTree: root.addChildren([
    entrance.addChildren(entrances),
    workspace.addChildren([...workspacePages, project.addChildren(projectPages)]),
    account.addChildren(accountPages),
    ...demo,
  ]),
  context: { client: undefined! }, // main.tsx hands it over
  defaultNotFoundComponent: Missing,
  defaultErrorComponent: PageFault,
  defaultPendingComponent: Pending,
  defaultPendingMs: 300,
  defaultPendingMinMs: 0,
})

declare module '@tanstack/react-router' {
  interface Register {
    router: typeof router
  }
}
