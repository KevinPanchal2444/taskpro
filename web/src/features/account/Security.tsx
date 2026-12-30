import '../../i18n/account'
import { useQueryClient, useSuspenseInfiniteQuery, useSuspenseQuery } from '@tanstack/react-query'
import { FormattedMessage, useIntl } from 'react-intl'
import { Area } from '../../api/Area'
import { ask } from '../../api/ask'
import { fieldOf, Form, useFields } from '../../api/Form'
import { queries } from '../../api/queries'
import { Button } from '../../ui/Button'
import { PasswordField } from '../../ui/fields'
import { say } from '../../ui/messages'
import { Moment } from '../../ui/Moment'
import { formClass, MarginPart, rowWidthClass } from '../../ui/small'
import { NewPassword, Whose } from './fields'
import { Head } from './Frame'

export function Security() {
  const { formatMessage } = useIntl()
  return (
    <>
      <Head title={formatMessage({ id: 'account.security' })} />
      <MarginPart margin={<FormattedMessage id="field.password" />} as="div">
        <ChangePassword />
      </MarginPart>
      <MarginPart margin={<FormattedMessage id="security.events" />} as="div">
        <Area failed={<FormattedMessage id="security.events.failed" />}>
          <Events />
        </Area>
      </MarginPart>
    </>
  )
}

function ChangePassword() {
  const { formatMessage } = useIntl()
  const client = useQueryClient()
  const { email } = useSuspenseQuery(queries.me).data
  const form = useFields({ present_password: '', password: '' })
  const send = async (body: { present_password: string; password: string }) => {
    await ask('POST /me/password', { body })
    form.reset()
    say(<FormattedMessage id="password.changed" />)
    void client.invalidateQueries({ queryKey: queries.me.queryKey })
  }
  return (
    <div className={formClass}>
      <Form form={form} onSend={send} action={<FormattedMessage id="password.change" />}>
        <Whose email={email} />
        <PasswordField
          label={formatMessage({ id: 'field.password.present' })}
          autoComplete="current-password"
          {...fieldOf(form, 'present_password', formatMessage({ id: 'field.password.missing' }))}
        />
        <NewPassword form={form} name="password" label={formatMessage({ id: 'field.password.new' })} />
      </Form>
    </div>
  )
}

const known = [
  'account_created',
  'address_change_started',
  'address_change_stopped',
  'address_changed',
  'confirm_failed',
  'made_admin',
  'password_changed',
  'password_link',
  'password_reset',
  'password_stopped',
  'session_ended',
  'sessions_ended',
  'setup_completed',
  'sign_in',
  'sign_in_failed',
] as const

function Events() {
  const { data, hasNextPage, fetchNextPage, isFetchingNextPage } = useSuspenseInfiniteQuery(queries.securityEvents)
  return (
    <>
      <ul>
        {data.pages
          .flatMap(p => p.items)
          .map(e => {
            const kind = known.find(k => k === e.kind)
            return (
              <li key={e.id} className={`${rowWidthClass} flex min-h-[2.5rem] flex-wrap items-center gap-x-4 px-2 py-1 max-medium:px-4`}>
                <span className="min-w-[9rem] flex-1">
                  {kind ? <FormattedMessage id={`security.${kind}`} /> : <FormattedMessage id="security.other" values={{ kind: e.kind }} />}
                </span>
                <span className="text-muted">{[e.device, e.ip].filter(Boolean).join(', ')}</span>
                <span className="min-w-[6rem] text-end text-muted max-medium:text-start">
                  <Moment at={e.created_at} />
                </span>
              </li>
            )
          })}
      </ul>
      {hasNextPage && (
        <div className="px-2 pt-2 max-medium:px-4">
          <Button working={isFetchingNextPage} onClick={() => fetchNextPage()}>
            <FormattedMessage id="security.more" />
          </Button>
        </div>
      )}
    </>
  )
}
