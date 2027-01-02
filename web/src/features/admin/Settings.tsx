import '../../i18n/admin'
import { useSuspenseQuery } from '@tanstack/react-query'
import { FormattedMessage, useIntl } from 'react-intl'
import { Area } from '../../api/Area'
import { fieldOf, Form, useSettings } from '../../api/Form'
import { Choices, TextField } from '../../ui/fields'
import { formClass, MarginPart } from '../../ui/small'
import { Head } from '../account'
import { adminQueries } from './queries'
import { useChangeSettings, wholeNumber } from './useChangeSettings'

export function Settings() {
  const { formatMessage } = useIntl()
  return (
    <>
      <Head title={formatMessage({ id: 'admin.title.settings' })} />
      <Area failed={<FormattedMessage id="admin.settings.failed" />}>
        <Fields />
      </Area>
    </>
  )
}

function Fields() {
  const { formatMessage } = useIntl()
  const s = useSuspenseQuery(adminQueries.settings).data
  const { form, typed } = useSettings<{ name: string; who_creates_workspaces: string; security_log_days: string }>({
    name: s.name,
    who_creates_workspaces: s.who_creates_workspaces,
    security_log_days: String(s.security_log_days),
  })
  const save = useChangeSettings()
  return (
    <MarginPart margin={<FormattedMessage id="admin.settings.server" />} as="div">
      <div className={formClass}>
        <Form
          form={form}
          onSend={values => {
            const { name, who_creates_workspaces: who, security_log_days: days } = typed(values)
            return save.mutateAsync({
              ...(name !== undefined && { name }),
              ...(who !== undefined && { who_creates_workspaces: who === 'everyone' ? 'everyone' : 'admins' }),
              ...(days !== undefined && { security_log_days: wholeNumber(days) }),
            })
          }}
          action={<FormattedMessage id="admin.settings.save" />}
        >
          <TextField
            label={formatMessage({ id: 'admin.settings.name' })}
            help={formatMessage({ id: 'admin.settings.name.help' })}
            autoComplete="off"
            maxLength={100}
            {...fieldOf(form, 'name', formatMessage({ id: 'admin.settings.name.missing' }))}
          />
          {/* The choices stand out at both sides. */}
          <div className="me-2">
            <Choices
              label={<FormattedMessage id="admin.settings.who" />}
              choices={(['admins', 'everyone'] as const).map(value => ({
                value,
                name: <FormattedMessage id={`admin.settings.who.${value}`} />,
                help: <FormattedMessage id={`admin.settings.who.${value}.help`} />,
              }))}
              {...fieldOf(form, 'who_creates_workspaces')}
            />
          </div>
          <TextField
            label={formatMessage({ id: 'admin.settings.log_days' })}
            help={formatMessage({ id: 'admin.settings.log_days.help' })}
            inputMode="numeric"
            autoComplete="off"
            {...fieldOf(form, 'security_log_days', formatMessage({ id: 'admin.settings.log_days.missing' }))}
          />
        </Form>
      </div>
    </MarginPart>
  )
}
