import { useSuspenseQuery } from '@tanstack/react-query'
import { useRouteContext } from '@tanstack/react-router'
import { queries } from '../api/queries'

/** The workspace whose page is open. The route has loaded it already. */
export const useWorkspace = () => useSuspenseQuery(queries.workspace(useRouteContext({ from: '/w/$slug' }).workspaceId)).data
