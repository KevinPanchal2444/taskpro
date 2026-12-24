import { useState } from 'react'
import { FormattedMessage, useIntl } from 'react-intl'
import { ask } from '../api/ask'
import { Form, useFields } from '../api/Form'
import { useLink } from '../api/link'
import { buttonLooks } from '../ui/Button'
import { Entrance, entranceTextClass } from './Entrance'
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
  const [done, setDone] = useState(false)
  const form = useFields({})
  const { endpoint, next, nextText } = links[which]
  const send = async () => {
    await ask(endpoint, { body: { token } })
    setDone(true)
  }
  if (done)
    return (
      <div role="status">
        <p className={`${entranceTextClass} mb-6`}>
          <FormattedMessage id={`address.${which}.done`} />
        </p>
        <a href={next} className={buttonLooks.main}>
          <FormattedMessage id={nextText} />
        </a>
      </div>
    )
  return (
    <Form form={form} onSend={send} action={<FormattedMessage id={`address.${which}.action`} />}>
      <p className={entranceTextClass}>
        <FormattedMessage id={`address.${which}.text`} />
      </p>
    </Form>
  )
}
