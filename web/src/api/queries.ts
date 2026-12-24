import { infiniteQueryOptions, queryOptions } from '@tanstack/react-query'
import { ask, recognise } from './ask'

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
