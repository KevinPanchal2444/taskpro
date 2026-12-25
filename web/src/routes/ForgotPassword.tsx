import '../i18n/account'
import { useState } from 'react'
import { FormattedMessage, useIntl } from 'react-intl'
import { ask } from '../api/ask'
import { fieldOf, Form, useFields } from '../api/Form'
import { TextField } from '../ui/fields'
import { Entrance, entranceTextClass } from './Entrance'

export function ForgotPassword() {
  const { formatMessage } = useIntl()
  const [sentTo, setSentTo] = useState('')
  const form = useFields({ email: '' })
  const send = async (body: { email: string }) => {
    await ask('POST /auth/password/forgot', { body })
    setSentTo(body.email.trim())
  }
  return (
    <Entrance title={formatMessage({ id: 'forgot.title' })}>
      {/* The same words whether the account exists or not. */}
      <p role="status" className={entranceTextClass}>
        {sentTo ? <FormattedMessage id="forgot.sent" values={{ address: <strong>{sentTo}</strong> }} /> : <FormattedMessage id="forgot.text" />}
      </p>
      {!sentTo && (
        <Form form={form} onSend={send} action={<FormattedMessage id="forgot.action" />}>
          <TextField
            label={formatMessage({ id: 'field.address' })}
            type="email"
            autoComplete="username"
            {...fieldOf(form, 'email', formatMessage({ id: 'field.address.missing' }))}
          />
        </Form>
      )}
      <p className="mt-6">
        <a href="/sign-in">
          <FormattedMessage id="forgot.back" />
        </a>
      </p>
    </Entrance>
  )
}
