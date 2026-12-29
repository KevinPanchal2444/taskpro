import { MutationCache, QueryCache, QueryClient } from '@tanstack/react-query'
import { complain } from '../ui/messages'
import { queries } from './queries'
import { Reason } from './Reason'
import { isGone } from './request'

// `request` repeats what may be repeated. "always" because the server may be in the same house and work without the internet,
// and because a change that waits in silence for the network would look saved.
const once = { retry: false, networkMode: 'always' } as const

export function createClient() {
  const client: QueryClient = new QueryClient({
    defaultOptions: { queries: { ...once, refetchOnReconnect: true }, mutations: once },
    queryCache: new QueryCache({
      onError: (fault, { queryKey }) => {
        const [kind, id] = queryKey
        if (kind !== 'workspace' || queryKey.length > 2 || !isGone(fault)) return // below it, only one thing is missing
        // The person was removed, or the workspace deleted. `useWorkspace` takes the page away, and then the rest goes too.
        client.setQueryData(queries.me.queryKey, me => me && { ...me, workspaces: me.workspaces.filter(w => w.id !== id) })
        setTimeout(() => client.removeQueries({ queryKey: [kind, id], type: 'inactive' }), 1_000)
      },
    }),
    // A failed change is always told: by whoever used `useChange`, or here.
    mutationCache: new MutationCache({
      onError: (fault, _sent, _result, change) => {
        if (!change.meta?.isTold) complain(<Reason fault={fault} changing />)
      },
    }),
  })
  return client
}
