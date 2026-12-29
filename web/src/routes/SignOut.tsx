import { useEffect } from 'react'
import { FormattedMessage, useIntl } from 'react-intl'
import { leaving, signOut, whoIsHere } from '../api/ask'
import { dropDraftsOf } from '../features/task/drafts'
import { Button, endsClass } from '../ui/Button'
import { usePageTitle } from '../ui/usePageTitle'

/** Instead of every page while somebody signs out. It is a part of the first script, because the server may be gone. */
export function SignOut() {
  const title = useIntl().formatMessage({ id: 'sign_out.action' })
  const isFailed = leaving.use() === 'failed'
  usePageTitle(title)
  // The old address can name a workspace. By now the page is gone that would keep a text that somebody is writing.
  useEffect(() => {
    history.replaceState(null, '', '/sign-in')
    dropDraftsOf(whoIsHere() ?? '')
  }, [])
  return (
    <main className="min-h-dvh bg-sheet">
      <div className="mx-auto w-full max-w-[24.5rem] px-4 pt-[min(16dvh,9rem)] pb-12">
        <h1>{title}</h1>
        <div role="alert" className="mt-3">
          {isFailed && <FormattedMessage id="sign_out.failed" />}
        </div>
        <div className={endsClass}>
          <Button kind="main" working={!isFailed} onClick={signOut}>
            <FormattedMessage id={isFailed ? 'action.try_again' : 'sign_out.action'} />
          </Button>
        </div>
      </div>
    </main>
  )
}
