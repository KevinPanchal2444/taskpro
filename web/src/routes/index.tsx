import type { FetchQueryOptions, QueryClient } from '@tanstack/react-query'
import {
  createRootRouteWithContext,
  createRoute,
  createRouter,
  notFound,
  Outlet,
  redirect,
  useSearch,
  type ErrorComponentProps,
  type ParsedLocation,
} from '@tanstack/react-router'
import type { ReactNode } from 'react'
import { queries } from '../api/queries'
import { askBoard } from '../features/board/columns'
import { askCalendar } from '../features/calendar/days'
import { askList } from '../features/list/columns'
import { readChanged, readShown, type Shown } from '../features/tasks/address'
import { today } from '../features/tasks/dates'
import type { AdminSearch } from '../features/admin'
import type { AuditFilter } from '../features/audit'
import { readSought } from '../features/search/sought'
import { askMyWork } from '../features/work/asked'
import { RequestFault } from '../api/request'
import { Loading } from '../ui/Loading'
import { Missing } from '../ui/Missing'
import { PageFault } from './PageFault'
import { loadPanel } from '../features/navigation'
import { later } from './later'
import { loadAgain, Root } from './Root'
import { safeTarget } from './target'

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
    const me = await client.ensureQueryData(queries.me)
    // After the page, which does not need them now. Later the server may be gone, and signing out, which stands in the
    // panel, must still work. If it fails, the next page tries again.
    setTimeout(() => void Promise.all([loadAgain(), loadPanel()]).catch(() => undefined), 1000)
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
    const { workspaces } = await signedIn(moment)
    if (workspaces.length === 1) throw redirect({ to: '/w/$slug', params: { slug: workspaces[0]!.slug }, replace: true })
  },
  component: later(() => import('./Start'), 'Start'),
})

const textOf = (value: unknown) => (typeof value === 'string' ? value : undefined)

const signIn = createRoute({
  getParentRoute: () => entrance,
  path: '/sign-in',
  validateSearch: (search): { to?: string; problem?: string } => ({ to: textOf(search.to), problem: textOf(search.problem) }),
  beforeLoad: async ({ context: { client }, search }) => {
    // Three questions at once: is somebody signed in already, is there anybody at all who could, and in which ways?
    const [me, setup] = await Promise.allSettled([client.fetchQuery(queries.me), client.fetchQuery(queries.setup), client.prefetchQuery(queries.about)])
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
  createRoute({ getParentRoute: () => entrance, path: '/signed-in', component: later(() => import('./SignedIn'), 'SignedIn') }),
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

/** The names of what a task has only the ids of. */
function loadWords(client: QueryClient, workspace: string) {
  for (const words of [queries.people, queries.labels, queries.taskTypes]) void client.prefetchQuery(words(workspace) as FetchQueryOptions)
}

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
    // The projects and views stand in the navigation, and must not push the entries below them down later. Without them it is there too.
    await Promise.all([client.ensureQueryData(queries.workspace(found.id)), client.prefetchQuery(queries.projects(found.id)), client.prefetchQuery(queries.views(found.id))])
    return { workspaceId: found.id }
  },
  component: later(() => import('./Workspace'), 'Workspace'),
})
const workspacePages = [
  createRoute({
    getParentRoute: () => workspace,
    path: '/',
    validateSearch: (search: Record<string, unknown>): Pick<Shown, 'task'> => ({ task: readShown(search).task }),
    loader: ({ context: { client, workspaceId } }) => {
      void client.prefetchQuery(queries.tasks(workspaceId, askMyWork))
      loadWords(client, workspaceId)
    },
    component: later(() => import('./MyWork'), 'MyWork'),
  }),
  createRoute({
    getParentRoute: () => workspace,
    path: '/inbox',
    validateSearch: (search: Record<string, unknown>): Pick<Shown, 'task'> & { show?: 'all' } => ({ task: readShown(search).task, show: search.show === 'all' ? 'all' : undefined }),
    loader: ({ context: { client, workspaceId } }) => loadWords(client, workspaceId),
    component: later(() => import('./Inbox'), 'Inbox'),
  }),
  createRoute({ getParentRoute: () => workspace, path: '/search', validateSearch: readSought, component: later(() => import('./Search'), 'Search') }),
  createRoute({ getParentRoute: () => workspace, path: '/projects', component: later(() => import('./Projects'), 'Projects') }),
  createRoute({
    getParentRoute: () => workspace,
    path: '/views/$id',
    validateSearch: readChanged,
    loader: async ({ context: { client, workspaceId }, params: { id } }) => {
      loadWords(client, workspaceId)
      // Somebody may have shared it a moment ago.
      const views = queries.views(workspaceId)
      if (id !== 'new' && !client.getQueryData(views.queryKey)?.some(v => v.id === id)) await client.fetchQuery({ ...views, staleTime: 0 })
    },
    component: later(() => import('./View'), 'SavedView'),
  }),
  createRoute({ getParentRoute: () => workspace, path: '/t/$key', component: later(() => import('./TaskPage'), 'TaskPage') }),
  createRoute({ getParentRoute: () => workspace, path: '/settings/general', component: later(() => import('./WorkspaceGeneral'), 'WorkspaceGeneral') }),
  createRoute({ getParentRoute: () => workspace, path: '/settings/types', component: later(() => import('./WorkspaceTypes'), 'WorkspaceTypes') }),
  createRoute({ getParentRoute: () => workspace, path: '/settings/fields', component: later(() => import('./WorkspaceFields'), 'WorkspaceFields') }),
  createRoute({ getParentRoute: () => workspace, path: '/settings/import', component: later(() => import('./WorkspaceImports'), 'WorkspaceImports') }),
  createRoute({ getParentRoute: () => workspace, path: '/settings/import/$id', component: later(() => import('./WorkspaceImport'), 'WorkspaceImport') }),
  createRoute({ getParentRoute: () => workspace, path: '/settings/webhooks', component: later(() => import('./Webhooks'), 'WorkspaceWebhooks') }),
  createRoute({ getParentRoute: () => workspace, path: '/settings/export', component: later(() => import('./WorkspaceExport'), 'WorkspaceExport') }),
  createRoute({ getParentRoute: () => workspace, path: '/settings/people', component: later(() => import('./WorkspacePeople'), 'WorkspacePeople') }),
  createRoute({ getParentRoute: () => workspace, path: '/settings/people/$id', component: later(() => import('./WorkspaceRoles'), 'WorkspacePerson') }),
  createRoute({ getParentRoute: () => workspace, path: '/settings/roles', component: later(() => import('./WorkspaceRoles'), 'WorkspaceRoles') }),
  // The page itself reads the filter and leaves out what makes no sense, because this file comes with every page.
  createRoute({ getParentRoute: () => workspace, path: '/settings/audit', validateSearch: (search: Record<string, unknown>): AuditFilter => search, component: later(() => import('./WorkspaceAudit'), 'WorkspaceAudit') }),
] as const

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
    return { projectId: found.id }
  },
  // Beside the loader of the page, which asks for its tasks.
  loader: async ({ context: { client, workspaceId, projectId } }) => void (await client.ensureQueryData(queries.project(workspaceId, projectId))),
})
const ProjectBoard = later(() => import('./ProjectBoard'), 'ProjectBoard')
const ProjectList = later(() => import('./ProjectList'), 'ProjectList')
const ProjectCalendar = later(() => import('./ProjectCalendar'), 'ProjectCalendar')
function InLayout() {
  const { layout } = useSearch({ from: '/w/$slug/p/$key/' })
  return layout === 'calendar' ? <ProjectCalendar /> : layout ? <ProjectList /> : <ProjectBoard />
}
const projectPages = [
  createRoute({
    getParentRoute: () => project,
    path: '/',
    validateSearch: readShown,
    loaderDeps: ({ search: { layout, finished, filter, sort, day, span } }) => ({ layout, finished, filter, sort, day, span }),
    // All at once, and while the script of the page is on its way. The page waits for it, and says what fails.
    loader: ({ context: { client, workspaceId, projectId }, deps }) => {
      const asked =
        deps.layout === 'calendar' ? Object.values(askCalendar(projectId, deps, today())) : [deps.layout ? askList(projectId, deps) : askBoard(projectId, deps.finished === 'all', deps.filter)]
      for (const one of asked) void client.prefetchQuery(queries.tasks(workspaceId, one))
      loadWords(client, workspaceId)
      void client.prefetchQuery(queries.projectPeople(workspaceId, projectId)) // for the menus, in which somebody may type at once
    },
    component: InLayout,
  }),
  createRoute({
    getParentRoute: () => project,
    path: '/bin',
    loader: ({ context: { client, workspaceId, projectId } }) => {
      void client.prefetchQuery(queries.bin(workspaceId, projectId))
      loadWords(client, workspaceId)
    },
    component: later(() => import('./ProjectBin'), 'ProjectBin'),
  }),
  createRoute({ getParentRoute: () => project, path: '/settings/general', component: later(() => import('./ProjectGeneral'), 'ProjectGeneral') }),
  createRoute({ getParentRoute: () => project, path: '/settings/people', component: later(() => import('./ProjectPeople'), 'ProjectPeople') }),
  createRoute({ getParentRoute: () => project, path: '/settings/statuses', component: later(() => import('./ProjectStatuses'), 'ProjectStatuses') }),
  createRoute({ getParentRoute: () => project, path: '/settings/webhooks', component: later(() => import('./Webhooks'), 'ProjectWebhooks') }),
  createRoute({ getParentRoute: () => project, path: '/settings/export', component: later(() => import('./ProjectExport'), 'ProjectExport') }),
  createRoute({ getParentRoute: () => project, path: '/settings/fields', component: later(() => import('./ProjectFields'), 'ProjectFields') }),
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
  createRoute({ getParentRoute: () => account, path: '/notifications', component: later(() => import('../features/account/Mails'), 'Mails') }),
  createRoute({
    getParentRoute: () => account,
    path: '/security',
    validateSearch: (search): { problem?: string } => ({ problem: textOf(search.problem) }),
    component: later(() => import('../features/account/Security'), 'Security'),
  }),
  createRoute({ getParentRoute: () => account, path: '/sessions', component: later(() => import('../features/account/Sessions'), 'Sessions') }),
] as const

/** What an instance administrator looks after. Everybody else does not get to know that there is such a page. */
const admin = createRoute({
  getParentRoute: () => root,
  path: '/admin',
  ...around,
  beforeLoad: async moment => {
    if (!(await signedIn(moment)).is_instance_admin) throw notFound()
  },
  component: later(() => import('./Admin'), 'Admin'),
})
const adminPages = [
  createRoute({
    getParentRoute: () => admin,
    path: '/',
    beforeLoad: () => {
      throw redirect({ to: '/admin/$page', params: { page: 'state' }, replace: true })
    },
  }),
  // One for all, because every route would make the first page of everybody larger.
  createRoute({ getParentRoute: () => admin, path: '/$page', validateSearch: (search: Record<string, unknown>): AdminSearch => search, component: later(() => import('./Admin'), 'AdminPage') }),
] as const

export const router = createRouter({
  routeTree: root.addChildren([
    entrance.addChildren(entrances),
    workspace.addChildren([...workspacePages, project.addChildren(projectPages)]),
    account.addChildren(accountPages),
    admin.addChildren(adminPages),
  ]),
  context: { client: undefined! }, // main.tsx hands it over
  defaultNotFoundComponent: Missing,
  defaultErrorComponent: PageFault,
  defaultPendingComponent: Pending,
  defaultPendingMs: 300,
  defaultPendingMinMs: 0,
})

// The scripts of a page begin to load at once, while its routes still ask the server one after the other who this is and
// where the project is. What fails here is said when the page is shown.
router.subscribe('onBeforeNavigate', ({ toLocation }) => {
  for (const { routeId, search } of router.matchRoutes(toLocation) as { routeId: string; search: Shown }[]) {
    const { layout } = search
    const page = routeId === '/w/$slug/p/$key/' ? (layout === 'calendar' ? ProjectCalendar : layout ? ProjectList : ProjectBoard) : router.routesById[routeId as '/w/$slug'].options.component
    void (page as { preload?: () => Promise<unknown> } | undefined)?.preload?.()
  }
})

declare module '@tanstack/react-router' {
  interface Register {
    router: typeof router
  }
}
