import { useSuspenseQuery } from '@tanstack/react-query'
import { FormattedMessage, useIntl } from 'react-intl'
import { fieldOf, Form, useSettings } from '../../api/Form'
import { TextField, TickBox } from '../../ui/fields'
import { formClass, MarginPart } from '../../ui/small'
import { adminQueries } from './queries'
import { useChangeSettings, wholeNumber } from './useChangeSettings'

/** What holds for everybody who signs in, with the number of people whom a change would concern. */
export function SignInRules() {
  const { formatMessage } = useIntl()
  const s = useSuspenseQuery(adminQueries.settings).data
  const { form, typed } = useSettings({ min_password_length: String(s.min_password_length), totp_required: s.totp_required, password_sign_in: s.password_sign_in })
  const save = useChangeSettings()
  return (
    <MarginPart margin={<FormattedMessage id="admin.rules" />} as="div">
      <div className={formClass}>
        <Form
          form={form}
          onSend={values => {
            const { min_password_length: length, ...rest } = typed(values)
            return save.mutateAsync({ ...rest, ...(length !== undefined && { min_password_length: wholeNumber(length) }) })
          }}
          action={<FormattedMessage id="admin.rules.save" />}
        >
          <TextField
            label={formatMessage({ id: 'admin.rules.length' })}
            help={formatMessage({ id: 'admin.rules.length.help' })}
            inputMode="numeric"
            autoComplete="off"
            {...fieldOf(form, 'min_password_length', formatMessage({ id: 'admin.rules.length.missing' }))}
          />
          <TickBox
            label={<FormattedMessage id="admin.rules.second_step" />}
            help={<FormattedMessage id="admin.rules.second_step.help" values={{ people: s.people_without_second_step }} />}
            {...fieldOf(form, 'totp_required')}
          />
          <TickBox
            label={<FormattedMessage id="admin.rules.password" />}
            help={<FormattedMessage id={s.password_sign_in ? 'admin.rules.password.help' : 'admin.rules.password.off'} values={{ people: s.people_without_provider }} />}
            {...fieldOf(form, 'password_sign_in')}
          />
        </Form>
      </div>
    </MarginPart>
  )
}
