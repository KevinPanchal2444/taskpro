import { Link, Outlet } from '@tanstack/react-router'
import { FormattedMessage, useIntl } from 'react-intl'
import { useLive } from '../api/live/useLive'
import { Head, PersonButton, PlaceButton } from '../features/account'
import { Entry, Frame } from '../features/navigation'
import { buttonLooks } from '../ui/Button'
import { Empty } from '../ui/Empty'
import { useWorkspace } from './useWorkspace'

/** The frame of every page of a workspace. It shows only the places that somebody's permissions open. */
export function Workspace() {
  const { formatMessage } = useIntl()
  const { id, name, slug, permissions } = useWorkspace()
  useLive(id)
  const entries = (
    <>
      <Entry icon="house" name={formatMessage({ id: 'navigation.start' })} to="/w/$slug" params={{ slug }} />
      {permissions.includes('members.read') && (
        <Entry icon="users-three" name={formatMessage({ id: 'people.title' })} to="/w/$slug/settings/people" params={{ slug }} />
      )}
      {permissions.includes('workspace.manage') && (
        <Entry icon="gear" name={formatMessage({ id: 'workspace.settings' })} to="/w/$slug/settings/general" params={{ slug }} />
      )}
    </>
  )
  return (
    <Frame place={<PlaceButton name={name} />} entries={entries} person={<PersonButton />}>
      <Outlet />
    </Frame>
  )
}

/** Until "My work" comes with the first tasks. */
export function WorkspaceStart() {
  const { name, slug, permissions } = useWorkspace()
  const invites = permissions.includes('invitations.manage')
  return (
    <>
      <Head title={name} />
      <div className="ps-[calc(var(--margin-column)+var(--space-8)-var(--space-1))] pe-6 max-medium:px-0 medium:@max-page-medium/page:ps-[calc(5.75rem+var(--space-8)-var(--space-1))]">
        <Empty text={<FormattedMessage id={invites ? 'workspace.start.invite' : 'workspace.start.text'} />}>
          {invites && (
            <Link to="/w/$slug/settings/people" params={{ slug }} className={buttonLooks.normal}>
              <FormattedMessage id="workspace.start.people" />
            </Link>
          )}
        </Empty>
      </div>
    </>
  )
}
