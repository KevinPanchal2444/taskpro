import { useRouter, useSearch } from '@tanstack/react-router'
import { FormattedMessage, useIntl } from 'react-intl'
import { SignInForm } from '../features/account/fields'
import { Entrance } from './Entrance'
import { safeTarget } from './target'

export function SignIn() {
  const { to } = useSearch({ from: '/entrance/sign-in' })
  const { history } = useRouter()
  return (
    <Entrance title={useIntl().formatMessage({ id: 'sign_in.title' })}>
      <SignInForm onSignedIn={async () => history.replace(safeTarget(to))} />
      <p className="mt-6">
        <a href="/forgot-password">
          <FormattedMessage id="sign_in.forgot" />
        </a>
      </p>
    </Entrance>
  )
}
