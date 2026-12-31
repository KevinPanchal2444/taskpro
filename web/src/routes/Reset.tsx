import '../i18n/account'
import { useState } from 'react'
import { FormattedMessage, useIntl } from 'react-intl'
import { ask } from '../api/ask'
import { Form, useFields } from '../api/Form'
import { useLink } from '../api/link'
import { NewPassword } from '../features/account/fields'
import { buttonLooks } from '../ui/Button'
import { Entrance, entranceTextClass, Result } from './Entrance'
import { NoLink } from './NoLink'

export function Reset() {
  const { formatMessage } = useIntl()
  const token = useLink()
  return <Entrance title={formatMessage({ id: 'reset.title' })}>{token ? <SetPassword key={token} token={token} /> : <NoLink />}</Entrance>
}

function SetPassword({ token }: { token: string }) {
  const { formatMessage } = useIntl()
  const [done, setDone] = useState(false)
  const form = useFields({ password: '' })
  const send = async ({ password }: { password: string }) => {
    await ask('POST /auth/password/reset', { body: { token, password } })
    setDone(true)
  }
  return (
    <>
      <Result>
        {done && (
          <>
            <p className={`${entranceTextClass} mb-6`}>
              <FormattedMessage id="reset.done" />
            </p>
            <a href="/sign-in" className={buttonLooks.main}>
              <FormattedMessage id="sign_in.action" />
            </a>
          </>
        )}
      </Result>
      {!done && (
        <>
          <Form form={form} onSend={send} action={<FormattedMessage id="reset.action" />}>
            <NewPassword form={form} name="password" label={formatMessage({ id: 'field.password.new' })} />
          </Form>
          <p className="mt-6">
            <a href="/forgot-password">
              <FormattedMessage id="reset.again" />
            </a>
          </p>
        </>
      )}
    </>
  )
}
