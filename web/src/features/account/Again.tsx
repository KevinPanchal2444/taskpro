import { useQueryClient } from '@tanstack/react-query'
import { useEffect } from 'react'
import { FormattedMessage, useIntl } from 'react-intl'
import { ask, leaving, needs, recognise, signOut } from '../../api/ask'
import { fieldOf, Form, useFields } from '../../api/Form'
import { queries } from '../../api/queries'
import { request } from '../../api/request'
import type { ProfileBody } from '../../api/gen/types'
import { Button, endsClass } from '../../ui/Button'
import { Dialog } from '../../ui/Dialog'
import { PasswordField } from '../../ui/fields'
import { usePageTitle } from '../../ui/usePageTitle'
import { SignInForm, Whose } from './fields'

/** The dialogs for what the server wants before it goes on. */
export const Again = () => (
  <>
    <ConfirmAgain />
    <SignInAgain />
  </>
)

/** Opens over the page when the session has ended. What was typed below it stays, and what was asked for goes on. */
function SignInAgain() {
  const { sign_in: answer } = needs.use()
  const email = useQueryClient().getQueryData(queries.me.queryKey)?.email
  const goOn = async () => {
    // Not with `ask`, which would wait for this dialog. For somebody else the page begins anew here.
    await recognise((await request('GET', '/me')) as ProfileBody)
    answer?.(true)
  }
  return (
    <Dialog title={<FormattedMessage id="again.sign_in.title" />} open={!!answer} onClose={() => answer?.(false)}>
      <p className="mt-3">
        <FormattedMessage id="again.sign_in.text" />
      </p>
      <SignInForm email={email} onSignedIn={goOn} />
    </Dialog>
  )
}

/** Opens before something sensitive, if the password was last asked for more than ten minutes ago. */
function ConfirmAgain() {
  const { password: answer } = needs.use()
  return (
    <Dialog title={<FormattedMessage id="again.confirm.title" />} open={!!answer} onClose={() => answer?.(false)}>
      <Confirm onDone={() => answer?.(true)} onCancel={() => answer?.(false)} />
    </Dialog>
  )
}

function Confirm({ onDone, onCancel }: { onDone: () => void; onCancel: () => void }) {
  const { formatMessage } = useIntl()
  const email = useQueryClient().getQueryData(queries.me.queryKey)?.email ?? ''
  const form = useFields({ password: '' })
  const send = async (body: { password: string }) => {
    await ask('POST /me/confirm', { body })
    onDone()
  }
  return (
    <Form form={form} onSend={send} onCancel={onCancel} action={<FormattedMessage id="again.confirm.action" />}>
      <p className="mt-3">
        <FormattedMessage id="again.confirm.text" />
      </p>
      <Whose email={email} />
      <PasswordField
        label={formatMessage({ id: 'field.password' })}
        autoComplete="current-password"
        {...fieldOf(form, 'password', formatMessage({ id: 'field.password.missing' }))}
      />
    </Form>
  )
}

/** Instead of every page while somebody signs out. It is loaded here, because the server may be gone. */
export function SignOut() {
  const title = useIntl().formatMessage({ id: 'sign_out.action' })
  const isFailed = leaving.use() === 'failed'
  usePageTitle(title)
  useEffect(() => history.replaceState(null, '', '/sign-in'), []) // The old address can name a workspace.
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
