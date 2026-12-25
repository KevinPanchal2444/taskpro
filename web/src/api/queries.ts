import { infiniteQueryOptions, queryOptions } from '@tanstack/react-query'
import { ask, recognise } from './ask'
import type { Asked, Tasks } from './live/lists'

/** `live` keeps what has this up to date, so that nobody needs to ask again. */
const kept = { staleTime: Infinity }

/** Everything that is loaded, with its place in memory. */
export const queries = {
  about: queryOptions({ queryKey: ['about'], queryFn: ({ signal }) => ask('GET /.well-known/taskpro', { signal }), staleTime: Infinity }),
  setup: queryOptions({ queryKey: ['setup'], queryFn: ({ signal }) => ask('GET /setup', { signal }) }),
  me: queryOptions({ queryKey: ['me'], queryFn: async ({ signal }) => recognise(await ask('GET /me', { signal })) }),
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
  labels: (id: string) =>
    queryOptions({
      queryKey: ['workspace', id, 'labels'],
      queryFn: async ({ signal }) => (await ask('GET /workspaces/{workspace_id}/labels', { signal, path: { workspace_id: id } })).items,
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
