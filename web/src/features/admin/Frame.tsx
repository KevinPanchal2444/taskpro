import type { ReactNode } from 'react'
import { useIntl } from 'react-intl'
import { PersonButton, PlaceButton } from '../account'
import { Entry, Frame } from '../navigation'

/** Around the pages of an instance administrator. */
export function AdminFrame({ children }: { children: ReactNode }) {
  const { formatMessage } = useIntl()
  return (
    <Frame
      place={<PlaceButton name={formatMessage({ id: 'admin.title' })} />}
      entries={<Entry icon="lock-simple" name={formatMessage({ id: 'admin.title.sign_in' })} to="/admin/sign-in" />}
      person={<PersonButton />}
    >
      {children}
    </Frame>
  )
}
