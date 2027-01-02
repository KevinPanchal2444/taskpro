import '../../i18n/admin'
import type { ReactNode } from 'react'
import { useIntl } from 'react-intl'
import { PersonButton, PlaceButton } from '../account'
import { Entry, Frame } from '../navigation'

/** Around the pages of an instance administrator. The jobs belong to the state, and the log to the people. */
export function AdminFrame({ children }: { children: ReactNode }) {
  const { formatMessage } = useIntl()
  return (
    <Frame
      place={<PlaceButton name={formatMessage({ id: 'admin.title' })} />}
      entries={
        <>
          <Entry icon="desktop" name={formatMessage({ id: 'admin.title.state' })} to="/admin/$page" params={{ page: 'state' }} />
          <Entry icon="users-three" name={formatMessage({ id: 'admin.title.people' })} to="/admin/$page" params={{ page: 'people' }} />
          <Entry icon="house" name={formatMessage({ id: 'admin.title.workspaces' })} to="/admin/$page" params={{ page: 'workspaces' }} />
          <Entry icon="lock-simple" name={formatMessage({ id: 'admin.title.sign_in' })} to="/admin/$page" params={{ page: 'sign-in' }} />
          <Entry icon="gear" name={formatMessage({ id: 'admin.title.settings' })} to="/admin/$page" params={{ page: 'settings' }} />
        </>
      }
      person={<PersonButton />}
    >
      {children}
    </Frame>
  )
}
