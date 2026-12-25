import { Outlet } from '@tanstack/react-router'
import { lazy, Suspense } from 'react'
import { FormattedMessage } from 'react-intl'
import { needs } from '../api/ask'
import { useConnected } from '../api/connection'
import { Bar } from '../ui/Bar'
import { Messages } from '../ui/messages'

/** The dialogs for signing in again. Loaded a moment after the first page of somebody who is signed in. */
export const loadAgain = () => import('../features/account/Again')
const Again = lazy(() => loadAgain().then(m => ({ default: m.Again })))

/** What stands around every page. */
export function Root() {
  const connected = useConnected()
  const isNeeded = Object.keys(needs.use()).length > 0 // It stays when it was needed once, so that it can close by itself.
  return (
    <div className="flex h-dvh flex-col">
      <Bar>{!connected && <FormattedMessage id="connection.lost" />}</Bar>
      <Outlet />
      <Suspense>{isNeeded && <Again />}</Suspense>
      <Messages />
    </div>
  )
}
