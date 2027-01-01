import '../i18n/account'
import { useEffect } from 'react'
import { FormattedMessage, useIntl } from 'react-intl'
import { tellOthers } from '../features/account/SignOn'
import { Entrance, entranceTextClass } from './Entrance'

/** Ends a sign-in through a provider that was begun in a dialog of another tab, which goes on by itself. */
export function SignedIn() {
  useEffect(() => {
    tellOthers()
    window.close()
  }, [])
  return (
    <Entrance title={useIntl().formatMessage({ id: 'sign_on.done' })}>
      <p className={entranceTextClass}>
        <FormattedMessage id="sign_on.done.text" />
      </p>
    </Entrance>
  )
}
