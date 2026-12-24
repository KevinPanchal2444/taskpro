import { useSuspenseQuery } from '@tanstack/react-query'
import { useRouteContext } from '@tanstack/react-router'
import { queries } from '../api/queries'
import { isGone } from '../api/request'

/** The workspace whose page is open. The route has loaded it already. Whoever loses it while the page is open sees it no longer. */
export function useWorkspace() {
  const { data, error } = useSuspenseQuery(queries.workspace(useRouteContext({ from: '/w/$slug' }).workspaceId))
  if (isGone(error)) throw error
  return data
}
