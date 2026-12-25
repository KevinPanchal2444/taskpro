import '../i18n/account'
import { useState } from 'react'
import { FormattedMessage, useIntl } from 'react-intl'
import { ask } from '../api/ask'
import { Form, useFields } from '../api/Form'
import { useLink } from '../api/link'
import { RequestFault } from '../api/request'
import { buttonLooks } from '../ui/Button'
import { Entrance, entranceTextClass, Result } from './Entrance'
import { NoLink } from './NoLink'

/** The two links of a change of address: from the mail to the new address, and from the one to the old address. */
const links = {
  confirm: { endpoint: 'POST /auth/email/confirm', next: '/', nextText: 'action.back_to_start' },
  stop: { endpoint: 'POST /auth/email/stop', next: '/forgot-password', nextText: 'field.password.new.set' },
} as const
type Props = { which: keyof typeof links }

export const ConfirmEmail = () => <MailedAddress which="confirm" />
export const StopEmailChange = () => <MailedAddress which="stop" />

function MailedAddress({ which }: Props) {
  const { formatMessage } = useIntl()
  const token = useLink()
  return <Entrance title={formatMessage({ id: `address.${which}.title` })}>{token ? <Decide key={token} which={which} token={token} /> : <NoLink />}</Entrance>
}

/** With a button, because some mail programs open every link to look at it. */
function Decide({ which, token }: Props & { token: string }) {
  const [done, setDone] = useState<'made' | 'ended'>()
  const form = useFields({})
  const { endpoint, next, nextText } = links[which]
  const send = async () => {
    try {
      await ask(endpoint, { body: { token } })
      setDone('made')
    } catch (e) {
      // Trying again would not help, and this page cannot send a new link.
      if (!(e instanceof RequestFault) || !e.fields.some(f => f.field === 'token')) throw e
      setDone('ended')
    }
  }
  return (
    <>
      <Result>
        {done && (
          <>
            <p className={`${entranceTextClass} mb-6`}>
              <FormattedMessage id={done === 'made' ? `address.${which}.done` : 'address.link.ended'} />
            </p>
            <a href={done === 'made' ? next : '/account/profile'} className={buttonLooks.main}>
              <FormattedMessage id={done === 'made' ? nextText : 'account.title'} />
            </a>
          </>
        )}
      </Result>
      {!done && (
        <Form form={form} onSend={send} action={<FormattedMessage id={`address.${which}.action`} />}>
          <p className={entranceTextClass}>
            <FormattedMessage id={`address.${which}.text`} />
          </p>
        </Form>
      )}
    </>
  )
}
