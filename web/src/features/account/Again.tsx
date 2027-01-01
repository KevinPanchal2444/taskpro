import { useQuery, useQueryClient } from '@tanstack/react-query'
import { useCallback } from 'react'
import { FormattedMessage, useIntl } from 'react-intl'
import { ask, needs, recognise } from '../../api/ask'
import { fieldOf, Form, useFields } from '../../api/Form'
import { queries } from '../../api/queries'
import { request } from '../../api/request'
import type { ProfileBody } from '../../api/gen/types'
import { Dialog } from '../../ui/Dialog'
import { PasswordField } from '../../ui/fields'
import { SignInForm, Whose } from './fields'
import { SignOnButtons } from './SignOn'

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
  const { data: about } = useQuery({ ...queries.about, enabled: !!answer })
  const goOn = useCallback(async () => {
    // Not with `ask`, which would wait for this dialog. For somebody else the page begins anew here.
    await recognise((await request('GET', '/me')) as ProfileBody)
    answer?.(true)
  }, [answer])
  return (
    <Dialog title={<FormattedMessage id="again.sign_in.title" />} open={!!answer} onClose={() => answer?.(false)}>
      <p className="mt-3">
        <FormattedMessage id="again.sign_in.text" />
      </p>
      <SignOnButtons providers={about?.providers ?? []} purpose="sign_in" onDone={goOn}>
        <SignInForm email={email} onSignedIn={goOn} />
      </SignOnButtons>
    </Dialog>
  )
}

/** Opens before something sensitive, if the password was last asked for more than ten minutes ago. */
function ConfirmAgain() {
  const { password: answer } = needs.use()
  return (
    <Dialog title={<FormattedMessage id="again.confirm.title" />} open={!!answer} onClose={() => answer?.(false)}>
      <Ways onDone={() => answer?.(true)} onCancel={() => answer?.(false)} />
    </Dialog>
  )
}

/** With the password, or for somebody who has none, with a fresh sign-in at a provider. */
function Ways(props: { onDone: () => void; onCancel: () => void }) {
  const me = useQueryClient().getQueryData(queries.me.queryKey)
  const isWithout = me?.has_password === false
  const { data } = useQuery({ ...queries.identities, enabled: isWithout })
  if (!isWithout) return <Confirm {...props} />
  return (
    <>
      <p className="mt-3">
        <FormattedMessage id="again.confirm.provider" />
      </p>
      <SignOnButtons providers={(data?.items ?? []).filter(p => p.connected_at && p.enabled)} purpose="confirm" onDone={props.onDone} />
    </>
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
