import { Outlet, useMatch } from '@tanstack/react-router'
import { FormattedMessage, useIntl } from 'react-intl'
import { useLive } from '../api/live/useLive'
import { PersonButton, PlaceButton } from '../features/account'
import { open, searchKeys, Shortcuts } from '../features/commands'
import { Entry, EntryButton, EntryHeading, Frame } from '../features/navigation'
import { ProjectEntries } from '../features/projects'
import { ViewEntries } from '../features/views'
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
  const task = useTaskPlace((project ?? view ?? work)?.search.task)
  const entries = (
    <>
      <EntryButton icon="magnifying-glass" name={formatMessage({ id: 'navigation.search' })} hint={searchKeys} onClick={() => open('search')} />
      <Entry icon="check-square" name={formatMessage({ id: 'navigation.work' })} to="/w/$slug" params={{ slug }} />
      <ProjectEntries workspace={workspace} />
      <ViewEntries workspace={workspace} />
      {/members.read|workspace.manage/.test(permissions.join()) && (
        <EntryHeading>
          <FormattedMessage id="navigation.workspace" />
        </EntryHeading>
      )}
      {permissions.includes('members.read') && (
        <Entry icon="users-three" name={formatMessage({ id: 'people.title' })} to="/w/$slug/settings/people" params={{ slug }} />
      )}
      {permissions.includes('workspace.manage') && (
        <Entry icon="gear" name={formatMessage({ id: 'workspace.settings' })} to="/w/$slug/settings/general" params={{ slug }} />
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
