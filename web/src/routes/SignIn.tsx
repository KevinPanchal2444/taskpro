import { useQuery } from '@tanstack/react-query'
import { useRouter, useSearch } from '@tanstack/react-router'
import { useState } from 'react'
import { FormattedMessage, useIntl } from 'react-intl'
import { queries } from '../api/queries'
import { SignInForm } from '../features/account/fields'
import { SignOnButtons, SignOnProblem } from '../features/account/SignOn'
import { Button } from '../ui/Button'
import { Entrance } from './Entrance'
import { safeTarget } from './target'

export function SignIn() {
  const { to, problem } = useSearch({ from: '/entrance/sign-in' })
  const { history } = useRouter()
  const { data: about } = useQuery(queries.about)
  const [isAdmin, setIsAdmin] = useState(false)
  const isOpen = isAdmin || !about || about.sign_in.includes('password')
  return (
    <Entrance title={useIntl().formatMessage({ id: 'sign_in.title' })}>
      <SignOnProblem problem={problem} />
      <SignOnButtons providers={about?.providers ?? []} purpose="sign_in" to={safeTarget(to)}>
        {isOpen ? (
          <>
            <SignInForm onSignedIn={async () => history.replace(safeTarget(to))} />
            <p className="mt-6">
              <a href="/forgot-password">
                <FormattedMessage id="sign_in.forgot" />
              </a>
            </p>
          </>
        ) : (
          // They must get in when the provider is down.
          <div className="mt-3">
            <Button onClick={() => setIsAdmin(true)}>
              <FormattedMessage id="sign_in.as_admin" />
            </Button>
          </div>
        )}
      </SignOnButtons>
    </Entrance>
  )
}
