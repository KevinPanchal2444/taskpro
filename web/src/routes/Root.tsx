import { Outlet } from '@tanstack/react-router'
import { FormattedMessage } from 'react-intl'
import { useConnected } from '../api/connection'
import { Bar } from '../ui/Bar'
import { Messages } from '../ui/messages'

/** What stands around every page. */
export function Root() {
  const connected = useConnected()
  return (
    <div className="flex h-dvh flex-col">
      <Bar>{!connected && <FormattedMessage id="connection.lost" />}</Bar>
      <Outlet />
      <Messages />
    </div>
  )
}
