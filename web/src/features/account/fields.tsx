import type { FieldValues, Path, UseFormReturn } from 'react-hook-form'
import { FormattedMessage, useIntl } from 'react-intl'
import { ask } from '../../api/ask'
import { fieldOf, Form, useFields } from '../../api/Form'
import { PasswordField, TextField } from '../../ui/fields'

/** Address and password. Sent without a mutation, because the memory of mutations would keep the password. */
export function SignInForm({ email = '', onSignedIn }: { email?: string; onSignedIn: () => Promise<unknown> }) {
  const { formatMessage } = useIntl()
  const form = useFields({ email, password: '' })
  const send = async (body: { email: string; password: string }) => {
    await ask('POST /auth/sign-in', { body })
    await onSignedIn()
  }
  return (
    <Form form={form} onSend={send} action={<FormattedMessage id="sign_in.action" />}>
      <TextField
        label={formatMessage({ id: 'field.address' })}
        type="email"
        autoComplete="username"
        {...fieldOf(form, 'email', formatMessage({ id: 'field.address.missing' }))}
      />
      <PasswordField
        label={formatMessage({ id: 'field.password' })}
        autoComplete="current-password"
        {...fieldOf(form, 'password', formatMessage({ id: 'field.password.missing' }))}
      />
    </Form>
  )
}

/** The rule is that of a server as it is installed. If an administrator has lowered it, this still asks for enough. */
export function NewPassword<T extends FieldValues>({ form, name, label }: { form: UseFormReturn<T>; name: Path<T>; label: string }) {
  const { formatMessage } = useIntl()
  return (
    <PasswordField
      label={label}
      help={formatMessage({ id: 'field.password.rule' })}
      autoComplete="new-password"
      {...fieldOf(form, name, formatMessage({ id: 'field.password.missing' }))}
    />
  )
}

/** Tells password managers whose password this is. */
export const Whose = ({ email }: { email: string }) => <input type="text" autoComplete="username" value={email} readOnly hidden />
