import { queryOptions } from '@tanstack/react-query'
import { ask } from './ask'
import type { RoleItem } from './gen/types'

// Not among the other queries, which every page loads.
/** The roles that the workspace has made itself. */
export const roles = (workspace: string) =>
  queryOptions({
    queryKey: ['workspace', workspace, 'roles'],
    queryFn: async ({ signal }) => (await ask('GET /workspaces/{workspace_id}/roles', { signal, path: { workspace_id: workspace } })).items,
  })

/** Nobody gives more than they have, and nobody changes somebody who has more. The server decides in any case. */
export const isWithin = (permissions: string[], mine: string[]) => permissions.every(p => mine.includes(p))

export const mayGive = (all: RoleItem[], scope: RoleItem['scope'], mine: string[]) => all.filter(r => r.scope === scope && isWithin(r.permissions, mine))
