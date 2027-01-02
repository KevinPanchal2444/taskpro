import { infiniteQueryOptions, queryOptions } from '@tanstack/react-query'
import { ask } from '../../api/ask'
import { isDay, spanOf } from '../tasks'

/** What stands in the address of a page: what is searched for among people and workspaces, and what of the log is shown. */
export type AdminSearch = LogFilter & { q?: string }
export type LogFilter = { person?: string; from?: string; to?: string }
const day = (value: unknown) => (isDay(value) ? value : undefined)
export const wordsOf = ({ q }: AdminSearch) => (typeof q === 'string' ? q : undefined)
export const readFilter = ({ person, from, to }: Record<string, unknown>): LogFilter => ({ person: typeof person === 'string' ? person : undefined, from: day(from), to: day(to) })

// Not among the other queries, which every page loads.
const settings = queryOptions({ queryKey: ['admin', 'settings'], queryFn: ({ signal }) => ask('GET /admin/settings', { signal }) })
/** It changes by itself, so it is asked again while somebody looks at it. */
const status = queryOptions({ queryKey: ['admin', 'status'], queryFn: ({ signal }) => ask('GET /admin/status', { signal }), refetchInterval: 30_000 })
const pages = { initialPageParam: '', getNextPageParam: (last: { next_cursor: string | null }) => last.next_cursor }
const at = (cursor: string) => cursor && { cursor }

const people = (q = '') =>
  infiniteQueryOptions({ queryKey: ['admin', 'people', q], queryFn: ({ signal, pageParam }) => ask('GET /admin/people', { signal, query: { ...(q && { q }), ...at(pageParam) } }), ...pages })
const workspaces = (q = '') =>
  infiniteQueryOptions({
    queryKey: ['admin', 'workspaces', q],
    queryFn: ({ signal, pageParam }) => ask('GET /admin/workspaces', { signal, query: { ...(q && { q }), ...at(pageParam) } }),
    ...pages,
  })
const jobs = (state: 'failed' | 'waiting') =>
  infiniteQueryOptions({ queryKey: ['admin', 'jobs', state], queryFn: ({ signal, pageParam }) => ask('GET /admin/jobs', { signal, query: { state, ...at(pageParam) } }), ...pages })
const log = ({ person, from, to }: LogFilter) =>
  infiniteQueryOptions({
    queryKey: ['admin', 'log', person, from, to],
    queryFn: ({ signal, pageParam }) => ask('GET /admin/security-events', { signal, query: { ...(person && { person }), ...spanOf(from, to), ...at(pageParam) } }),
    ...pages,
  })

export const adminQueries = { settings, status, people, workspaces, jobs, log }
