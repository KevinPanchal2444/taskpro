import { FormattedMessage, useIntl } from 'react-intl'
import { fieldOf, Form, useFields } from '../../api/Form'
import { Dialog } from '../../ui/Dialog'
import { TextField } from '../../ui/fields'
import { today } from './dates'

type Props = { title: string; open: boolean; day: string | null; onPick: (day: string) => void; onClose: () => void }

/** For a day that the menu does not offer. */
export const PickDay = ({ title, open, onClose, ...rest }: Props) => (
  <Dialog title={title} open={open} onClose={onClose}>
    <Fields onClose={onClose} {...rest} />
  </Dialog>
)

function Fields({ day, onPick, onClose }: Omit<Props, 'title' | 'open'>) {
  const { formatMessage } = useIntl()
  const form = useFields({ day: day ?? today() })
  const send = ({ day }: { day: string }) => {
    onClose()
    onPick(day)
    return Promise.resolve()
  }
  return (
    <Form form={form} onSend={send} onCancel={onClose} action={<FormattedMessage id="due.set" />}>
      <TextField type="date" max="9999-12-31" label={formatMessage({ id: 'due.day' })} {...fieldOf(form, 'day', formatMessage({ id: 'due.missing' }))} />
    </Form>
  )
}
