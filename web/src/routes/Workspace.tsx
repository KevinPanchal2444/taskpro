import { useQuery } from '@tanstack/react-query'
import { Outlet, useMatch } from '@tanstack/react-router'
import { FormattedMessage, useIntl } from 'react-intl'
import type { WorkspaceBody } from '../api/gen/types'
import { useLive } from '../api/live/useLive'
import { queries } from '../api/queries'
import { PersonButton, PlaceButton } from '../features/account'
import { open, searchKeys, Shortcuts } from '../features/commands'
import { Entry, EntryButton, EntryHeading, Frame, useNarrow } from '../features/navigation'
import { ProjectEntries } from '../features/projects'
import { ViewEntries } from '../features/views'
import { settingsFor } from '../features/workspaces'
import { useTaskPlace } from './TaskPlace'
import { useWorkspace } from './useWorkspace'

/** The frame of every page of a workspace. It shows only the places that somebody's permissions open. */
export function Workspace() {
  const { formatMessage } = useIntl()
  const workspace = useWorkspace()
  const { id, name, slug, permissions } = workspace
  useLive(id)
  const project = useMatch({ from: '/w/$slug/p/$key/', shouldThrow: false })
  const work = useMatch({ from: '/w/$slug/', shouldThrow: false })
  const view = useMatch({ from: '/w/$slug/views/$id', shouldThrow: false })
  const inbox = useMatch({ from: '/w/$slug/inbox', shouldThrow: false })
  const task = useTaskPlace((project ?? view ?? work ?? inbox)?.search.task)
  const settings = settingsFor(workspace)[0]
  const isNarrow = useNarrow() // The bar at the bottom has the projects first, as the apps have.
  const entries = (
    <>
      <EntryButton icon="magnifying-glass" name={formatMessage({ id: 'navigation.search' })} hint={searchKeys} onClick={() => open('search')} />
      <Entry icon="check-square" name={formatMessage({ id: 'navigation.work' })} to="/w/$slug" params={{ slug }} />
      {!isNarrow && <InboxEntry workspace={workspace} />}
      <ProjectEntries workspace={workspace} />
      {isNarrow && <InboxEntry workspace={workspace} />}
      <ViewEntries workspace={workspace} />
      {(settings || permissions.includes('members.read')) && (
        <EntryHeading>
          <FormattedMessage id="navigation.workspace" />
        </EntryHeading>
      )}
      {permissions.includes('members.read') && (
        <Entry icon="users-three" name={formatMessage({ id: 'people.title' })} to="/w/$slug/settings/people" params={{ slug }} />
      )}
      {settings && (
        <Entry icon="gear" name={formatMessage({ id: 'workspace.settings' })} to={`/w/$slug/settings/${settings}`} params={{ slug }} />
      )}
    </>
  )
  return (
    <Frame place={<PlaceButton name={name} />} entries={entries} person={<PersonButton />} task={task} onGround={!!project || !!view}>
      <Outlet />
      <Shortcuts key={id} workspace={workspace} />
    </Frame>
  )
}

const mostCounted = 99

/** The only entry with a number. If that cannot be loaded, the entry is there without it. */
function InboxEntry({ workspace: { id, slug } }: { workspace: WorkspaceBody }) {
  const { formatMessage } = useIntl()
  const unread = useQuery(queries.unread(id)).data?.unread
  const count = unread ? (unread > mostCounted ? `${mostCounted}+` : String(unread)) : undefined
  return <Entry icon="tray" name={formatMessage({ id: 'navigation.inbox' })} count={count} label={count && formatMessage({ id: 'navigation.inbox.unread' }, { count })} to="/w/$slug/inbox" params={{ slug }} />
}
