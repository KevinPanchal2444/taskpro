import { MutationCache, QueryClient } from '@tanstack/react-query'
import { complain } from '../ui/messages'
import { Reason } from './Reason'

// `request` repeats what may be repeated. "always" because the server may be in the same house and work without the internet,
// and because a change that waits in silence for the network would look saved.
const once = { retry: false, networkMode: 'always' } as const

export const createClient = () =>
  new QueryClient({
    defaultOptions: { queries: { ...once, refetchOnReconnect: true }, mutations: once },
    // A failed change is always told: by whoever used `useChange`, or here.
    mutationCache: new MutationCache({
      onError: (fault, _sent, _result, change) => {
        if (!change.meta?.isTold) complain(<Reason fault={fault} changing />)
      },
    }),
  })
