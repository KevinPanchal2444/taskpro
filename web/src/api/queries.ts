import { infiniteQueryOptions, queryOptions, replaceEqualDeep } from '@tanstack/react-query'
import { ask, recognise } from './ask'
import type { Category } from '../ui/StatusBox'
import type { TaskBody } from './gen/types'
import type { Asked, Tasks } from './live/lists'

/** `live` keeps what has this up to date, so that nobody needs to ask again. */
const kept = { staleTime: Infinity }

/** An answer can come later than a newer one, if it was asked for before somebody changed the task. */
const newest = (old: unknown, now: unknown) => ((old as TaskBody | undefined)?.seq ?? 0) > (now as TaskBody).seq ? old : replaceEqualDeep(old, now)

/** What somebody searches for. The ids are those of a project and of a person. */
export type Sought = { q?: string; project?: string; status?: string; person?: string }

/** Everything that is loaded, with its place in memory. */
export const queries = {
  about: queryOptions({ queryKey: ['about'], queryFn: ({ signal }) => ask('GET /.well-known/taskpro', { signal }), staleTime: Infinity }),
  setup: queryOptions({ queryKey: ['setup'], queryFn: ({ signal }) => ask('GET /setup', { signal }) }),
  me: queryOptions({ queryKey: ['me'], queryFn: async ({ signal }) => recognise(await ask('GET /me', { signal })) }),
  identities: queryOptions({ queryKey: ['me', 'identities'], queryFn: ({ signal }) => ask('GET /me/identities', { signal }) }),
  secondStep: queryOptions({ queryKey: ['me', 'totp'], queryFn: ({ signal }) => ask('GET /me/totp', { signal }) }),
  providers: queryOptions({ queryKey: ['admin', 'providers'], queryFn: ({ signal }) => ask('GET /admin/providers', { signal }) }),
  sessions: queryOptions({ queryKey: ['me', 'sessions'], queryFn: ({ signal }) => ask('GET /me/sessions', { signal }) }),
  securityEvents: infiniteQueryOptions({
    queryKey: ['me', 'security-events'],
    queryFn: ({ signal, pageParam }) => ask('GET /me/security-events', { signal, query: { limit: 20, ...(pageParam && { cursor: pageParam }) } }),
    initialPageParam: '',
    getNextPageParam: last => last.next_cursor,
  }),
  workspace: (id: string) =>
    queryOptions({ queryKey: ['workspace', id], queryFn: ({ signal }) => ask('GET /workspaces/{workspace_id}', { signal, path: { workspace_id: id } }) }),
  members: (id: string) =>
    queryOptions({
      queryKey: ['workspace', id, 'members'],
      queryFn: ({ signal }) => all(query => ask('GET /workspaces/{workspace_id}/members', { signal, query, path: { workspace_id: id } })),
    }),
  invitations: (id: string) =>
    queryOptions({
      queryKey: ['workspace', id, 'invitations'],
      queryFn: ({ signal }) => all(query => ask('GET /workspaces/{workspace_id}/invitations', { signal, query, path: { workspace_id: id } })),
    }),
  /** Everybody whom a task can name, also those who have left. Guests see the people of their projects. */
  people: (id: string) =>
    queryOptions({
      queryKey: ['workspace', id, 'people'],
      queryFn: ({ signal }) => all(query => ask('GET /workspaces/{workspace_id}/people', { signal, query, path: { workspace_id: id } })),
      ...kept,
    }),
  /** What comes by mail. It belongs to the person, so what changes in the workspace does not touch it. */
  mailSettings: (id: string) =>
    queryOptions({
      queryKey: ['me', 'mails', id],
      queryFn: async ({ signal }) => (await ask('GET /workspaces/{workspace_id}/notification-settings', { signal, path: { workspace_id: id } })).mail,
    }),
  /** How much of the inbox is unread. */
  unread: (id: string) =>
    queryOptions({ queryKey: ['workspace', id, 'inbox'], queryFn: ({ signal }) => ask('GET /workspaces/{workspace_id}/notifications/count', { signal, path: { workspace_id: id } }), ...kept }),
  inbox: (id: string, isAll: boolean) =>
    infiniteQueryOptions({
      queryKey: ['workspace', id, 'inbox', isAll],
      queryFn: ({ signal, pageParam }) =>
        ask('GET /workspaces/{workspace_id}/notifications', { signal, path: { workspace_id: id }, query: { unread: !isAll, ...(pageParam && { cursor: pageParam }) } }),
      initialPageParam: '',
      getNextPageParam: last => last.next_cursor,
    }),
  labels: (id: string) =>
    queryOptions({
      queryKey: ['workspace', id, 'labels'],
      queryFn: async ({ signal }) => (await ask('GET /workspaces/{workspace_id}/labels', { signal, path: { workspace_id: id } })).items,
      ...kept,
    }),
  fields: (id: string) =>
    queryOptions({
      queryKey: ['workspace', id, 'fields'],
      queryFn: async ({ signal }) => (await ask('GET /workspaces/{workspace_id}/fields', { signal, path: { workspace_id: id } })).items,
      ...kept,
    }),
  imports: (id: string) =>
    queryOptions({ queryKey: ['workspace', id, 'imports'], queryFn: async ({ signal }) => (await ask('GET /workspaces/{workspace_id}/imports', { signal, path: { workspace_id: id } })).items }),
  /** One import. While it runs, it is asked every second, because its steps are no events. */
  import: (id: string, one: string) =>
    queryOptions({
      queryKey: ['workspace', id, 'imports', one],
      queryFn: ({ signal }) => ask('GET /workspaces/{workspace_id}/imports/{id}', { signal, path: { workspace_id: id, id: one } }),
      refetchInterval: ({ state: { data } }) => (data?.state === 'running' ? 1_000 : false),
    }),
  /** One's own exports. While one is being written, they are asked every two seconds, because its steps are no events. */
  exports: (id: string) =>
    queryOptions({
      queryKey: ['workspace', id, 'exports'],
      queryFn: async ({ signal }) => (await ask('GET /workspaces/{workspace_id}/exports', { signal, path: { workspace_id: id } })).items,
      refetchInterval: ({ state: { data } }) => (data?.some(e => e.state === 'waiting' || e.state === 'running') ? 2_000 : false),
    }),
  /** What did not come over in the run that ended then. */
  importProblems: (id: string, one: string, ended: string | null) =>
    infiniteQueryOptions({
      queryKey: ['workspace', id, 'imports', one, 'problems', ended],
      queryFn: ({ signal, pageParam }) => ask('GET /workspaces/{workspace_id}/imports/{id}/problems', { signal, path: { workspace_id: id, id: one }, query: pageParam ? { cursor: pageParam } : {} }),
      initialPageParam: '',
      getNextPageParam: last => last.next_cursor,
    }),
  /** Saved filters: one's own, and those that others share. */
  views: (id: string) =>
    queryOptions({
      queryKey: ['workspace', id, 'views'],
      queryFn: async ({ signal }) => (await ask('GET /workspaces/{workspace_id}/views', { signal, path: { workspace_id: id } })).items,
      ...kept,
    }),
  taskTypes: (id: string) =>
    queryOptions({
      queryKey: ['workspace', id, 'types'],
      queryFn: async ({ signal }) => (await ask('GET /workspaces/{workspace_id}/task-types', { signal, path: { workspace_id: id } })).items,
      ...kept,
    }),
  /** Those that can be worked in. */
  projects: (id: string) =>
    queryOptions({
      queryKey: ['workspace', id, 'projects'],
      queryFn: ({ signal }) => all(query => ask('GET /workspaces/{workspace_id}/projects', { signal, query, path: { workspace_id: id } })),
      ...kept,
    }),
  /** `archived`, or `deleted` in the last 30 days. */
  projectsPutAway: (id: string, state: 'archived' | 'deleted') =>
    queryOptions({
      queryKey: ['workspace', id, 'projects', state],
      queryFn: ({ signal }) => all(query => ask('GET /workspaces/{workspace_id}/projects', { signal, query: { ...query, state }, path: { workspace_id: id } })),
    }),
  /** Private ones that somebody may join who takes no part in them. */
  projectsToJoin: (id: string) =>
    queryOptions({
      queryKey: ['workspace', id, 'projects', 'private'],
      queryFn: ({ signal }) => all(query => ask('GET /workspaces/{workspace_id}/projects/private', { signal, query, path: { workspace_id: id } })),
    }),
  projectPeople: (id: string, project: string) =>
    queryOptions({
      queryKey: ['workspace', id, 'people', project],
      queryFn: ({ signal }) => all(query => ask('GET /workspaces/{workspace_id}/projects/{id}/members', { signal, query, path: { workspace_id: id, id: project } })),
    }),
  project: (id: string, project: string) =>
    queryOptions({
      queryKey: ['workspace', id, 'project', project],
      queryFn: ({ signal }) => ask('GET /workspaces/{workspace_id}/projects/{id}', { signal, path: { workspace_id: id, id: project } }),
      ...kept,
    }),
  task: (id: string, task: string) =>
    queryOptions({ queryKey: ['workspace', id, 'task', task], queryFn: ({ signal }) => ask('GET /workspaces/{workspace_id}/tasks/{id}', { signal, path: { workspace_id: id, id: task } }), structuralSharing: newest, ...kept }),
  /** The id of the task with this key, such as OPS-12. The task itself is loaded with it. */
  taskByKey: (id: string, key: string) =>
    queryOptions({
      queryKey: ['workspace', id, 'task-key', key],
      queryFn: async ({ signal, client }) => {
        const task = await ask('GET /workspaces/{workspace_id}/task-keys/{key}', { signal, path: { workspace_id: id, key } })
        client.setQueryData(['workspace', id, 'task', task.id], task)
        return task.id
      },
      ...kept,
    }),
  // shortcut: every page of both at once, until a task has thousands of comments
  comments: (id: string, task: string) =>
    queryOptions({
      queryKey: ['workspace', id, 'task', task, 'comments'],
      queryFn: ({ signal }) => all(query => ask('GET /workspaces/{workspace_id}/tasks/{id}/comments', { signal, query, path: { workspace_id: id, id: task } })),
      ...kept,
    }),
  history: (id: string, task: string) =>
    queryOptions({
      queryKey: ['workspace', id, 'task', task, 'history'],
      queryFn: ({ signal }) => all(query => ask('GET /workspaces/{workspace_id}/tasks/{id}/history', { signal, query, path: { workspace_id: id, id: task } })),
      ...kept,
    }),
  /** What was deleted in the last 30 days. shortcut: every page at once, until somebody deletes thousands of tasks */
  bin: (id: string, project: string) =>
    queryOptions({
      queryKey: ['workspace', id, 'bin', project],
      queryFn: ({ signal }) => all(query => ask('GET /workspaces/{workspace_id}/projects/{id}/bin', { signal, query, path: { workspace_id: id, id: project } })),
    }),
  /** The best 50 tasks with these words. `live` does not keep it up to date, so it is asked again when it is shown again. */
  search: (id: string, { q = '', project, status, person }: Sought) =>
    queryOptions({
      queryKey: ['workspace', id, 'search', { q, project, status, person }],
      queryFn: ({ signal }) =>
        ask('GET /workspaces/{workspace_id}/search', {
          signal,
          path: { workspace_id: id },
          query: { q, ...(project && { project_id: project }), ...(status && { status_category: status as Category }), ...(person && { assignee_id: person }) },
        }),
    }),
  /** A list or a board. Its rules come later than the page's frame, because they are not small. */
  tasks: (id: string, asked: Asked) =>
    queryOptions({
      queryKey: ['workspace', id, 'tasks', asked],
      queryFn: async ({ signal, client, queryKey }) => (await import('./live/lists')).loadTasks(id, asked, client.getQueryData<Tasks>(queryKey), signal),
      structuralSharing: false, // comparing 20,000 tasks field by field would take longer than drawing them
      ...kept,
    }),
}

/** Every page of a list. */
async function all<T>(load: (query: { limit: number; cursor?: string }) => Promise<{ items: T[]; next_cursor: string | null }>) {
  const items: T[] = []
  for (let cursor: string | null | undefined; cursor !== null; ) {
    const page = await load({ limit: 200, ...(cursor && { cursor }) })
    items.push(...page.items)
    cursor = page.next_cursor
  }
  return items
}
