import '../../i18n/account'
import { useQuery } from '@tanstack/react-query'
import { useState } from 'react'
import type { FieldValues, Path, UseFormReturn } from 'react-hook-form'
import { FormattedMessage, useIntl } from 'react-intl'
import { ask } from '../../api/ask'
import { fieldOf, Form, useFields } from '../../api/Form'
import { queries } from '../../api/queries'
import { PasswordField, TextField, Wrong } from '../../ui/fields'
import { SecondStep } from './SecondStep'

/** Address and password, and the second step if there is one. Sent without a mutation, because the memory of mutations would keep the password. */
export function SignInForm({ email = '', onSignedIn }: { email?: string; onSignedIn: () => Promise<unknown> }) {
  const { formatMessage } = useIntl()
  const form = useFields({ email, password: '' })
  const [missing, setMissing] = useState<'code' | 'set_up'>()
  const [why, setWhy] = useState<string>()
  const send = async (body: { email: string; password: string }) => {
    const { needs } = await ask('POST /auth/sign-in', { body })
    setWhy(undefined)
    if (needs === 'nothing') return onSignedIn()
    form.reset({ email: body.email, password: '' })
    setMissing(needs)
  }
  const again = (why?: string) => {
    setMissing(undefined)
    setWhy(why)
  }
  if (missing) return <SecondStep needs={missing} onSignedIn={onSignedIn} onAgain={again} />
  return (
    <Form form={form} onSend={send} action={<FormattedMessage id="sign_in.action" />}>
      {why && <WhyAgain why={why} />}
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

/** Why the password is asked for once more after it was right. */
export const WhyAgain = ({ why }: { why: string }) => (
  <div role="alert" className="*:items-start *:px-0 *:pt-3 *:pb-0">
    <Wrong>{why}</Wrong>
  </div>
)

type NewPasswordProps<T extends FieldValues> = {
  form: UseFormReturn<T>
  name: Path<T>
  label: string
  /** Looks at the length before anything is sent. Only for a server that is new, because an administrator can change the rule meanwhile. */
  isFirst?: boolean
}

export function NewPassword<T extends FieldValues>({ form, name, label, isFirst }: NewPasswordProps<T>) {
  const { formatMessage } = useIntl()
  const length = useQuery(queries.about).data?.min_password_length ?? 15 // that of a server as it is installed
  const missing = formatMessage({ id: 'field.password.missing' })
  const problem = (password: string) => {
    if (!password.trim()) return missing
    return [...password].length < length ? formatMessage({ id: 'field.password.short' }, { length }) : undefined
  }
  return (
    <PasswordField
      label={label}
      help={formatMessage({ id: 'field.password.rule' }, { length })}
      autoComplete="new-password"
      {...fieldOf(form, name, isFirst ? problem : missing)}
    />
  )
}

/** Tells password managers whose password this is. */
export const Whose = ({ email }: { email: string }) => <input type="text" autoComplete="username" value={email} readOnly hidden />
