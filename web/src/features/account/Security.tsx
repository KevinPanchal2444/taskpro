import '../../i18n/account'
import { useMutation, useQueryClient, useSuspenseInfiniteQuery, useSuspenseQuery } from '@tanstack/react-query'
import { useSearch } from '@tanstack/react-router'
import { FormattedMessage, useIntl } from 'react-intl'
import { useState } from 'react'
import { Area } from '../../api/Area'
import { ask } from '../../api/ask'
import { fieldOf, Form, useFields } from '../../api/Form'
import { queries } from '../../api/queries'
import { useDialog } from '../../api/useDialog'
import { Reason } from '../../api/Reason'
import { Button } from '../../ui/Button'
import { PasswordField } from '../../ui/fields'
import { complain, say } from '../../ui/messages'
import { Moment } from '../../ui/Moment'
import { formClass, MarginPart, rowWidthClass } from '../../ui/small'
import { NewPassword, Whose } from './fields'
import { Head } from './Frame'
import type { What } from './SecondStepDialog'
import { SignOnProblem, useSignOn } from './SignOn'
import { Tokens } from './Tokens'

export function Security() {
  const { formatMessage } = useIntl()
  const { has_password } = useSuspenseQuery(queries.me).data
  return (
    <>
      <Head title={formatMessage({ id: 'account.security' })} />
      <MarginPart margin={<FormattedMessage id="field.password" />} as="div">
        {has_password ? <ChangePassword /> : <NoPassword />}
      </MarginPart>
      {has_password && (
        <Area failed={<FormattedMessage id="second_step.failed" />}>
          <MySecondStep />
        </Area>
      )}
      <Area failed={<FormattedMessage id="sign_on.failed" />}>
        <Identities />
      </Area>
      <Area failed={<FormattedMessage id="tokens.failed" />}>
        <Tokens />
      </Area>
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

function NoPassword() {
  const { sign_in } = useSuspenseQuery(queries.about).data
  return (
    <div className={formClass}>
      <p>
        <FormattedMessage id="password.none" />
      </p>
      {sign_in.includes('password') && (
        <p className="mt-3">
          <a href="/forgot-password">
            <FormattedMessage id="password.set" />
          </a>
        </p>
      )}
    </div>
  )
}

function MySecondStep() {
  const { on_since, recovery_codes_left, required } = useSuspenseQuery(queries.secondStep).data
  const dialog = useDialog(() => import('./SecondStepDialog').then(m => m.SecondStepDialog))
  const [what, setWhat] = useState<What>('on')
  const [isOpen, setIsOpen] = useState(false)
  const open = (what: What) => {
    setWhat(what)
    setIsOpen(true)
    void dialog.load()
  }
  return (
    <MarginPart margin={<FormattedMessage id="second_step.title" />} as="div">
      <div className={formClass} tabIndex={-1} data-second-step>
        <p>
          {on_since ? (
            <FormattedMessage id="second_step.state.on" values={{ when: <Moment at={on_since} />, codes: recovery_codes_left }} />
          ) : (
            <FormattedMessage id="second_step.state.off" />
          )}
        </p>
        <div className="mt-3 flex flex-wrap gap-2">
          {on_since ? (
            <>
              <Button working={dialog.isLoading && what === 'codes'} onClick={() => open('codes')}>
                <FormattedMessage id="second_step.codes.new" />
              </Button>
              <Button working={dialog.isLoading && what === 'off'} onClick={() => open('off')}>
                <FormattedMessage id="second_step.switch_off" />
              </Button>
            </>
          ) : (
            <Button working={dialog.isLoading} onClick={() => open('on')}>
              <FormattedMessage id="second_step.set_up" />
            </Button>
          )}
        </div>
      </div>
      {dialog.show({ what, required, open: isOpen, onClose: () => setIsOpen(false) })}
    </MarginPart>
  )
}

/** With which providers somebody can sign in to this account. Nothing if the server has none. */
function Identities() {
  const { formatMessage } = useIntl()
  const client = useQueryClient()
  const { problem } = useSearch({ strict: false }) as { problem?: string }
  const { items } = useSuspenseQuery(queries.identities).data
  const connect = useSignOn('connect', '/account/security')
  const disconnect = useMutation({
    mutationFn: ({ id }: { id: string; name: string }) => ask('DELETE /me/identities/{provider_id}', { path: { provider_id: id } }),
    onSuccess: async (_, { name }) => {
      await client.invalidateQueries({ queryKey: queries.identities.queryKey })
      say(<FormattedMessage id="sign_on.disconnected" values={{ provider: name }} />)
    },
  })
  if (!items.length) return null
  return (
    <MarginPart margin={<FormattedMessage id="sign_on.title" />} as="div">
      <div className="ps-2 max-medium:px-4">
        <SignOnProblem problem={problem} />
      </div>
      <ul>
        {items.map(({ id, name, connected_at, last_used_at }) => (
          <li key={id} className={`${rowWidthClass} flex min-h-[3rem] items-center gap-3 px-2 py-1 max-medium:px-4`}>
            <span className="min-w-0 flex-1 wrap-anywhere">
              {name}
              <span className="block text-muted">
                {connected_at ? (
                  <FormattedMessage id="sign_on.connected" values={{ when: <Moment at={last_used_at ?? connected_at} /> }} />
                ) : (
                  <FormattedMessage id="sign_on.not_connected" />
                )}
              </span>
            </span>
            {connected_at ? (
              <Button
                working={disconnect.isPending && disconnect.variables.id === id}
                aria-label={formatMessage({ id: 'sign_on.disconnect.this' }, { provider: name })}
                onClick={() => disconnect.mutate({ id, name })}
              >
                <FormattedMessage id="sign_on.disconnect" />
              </Button>
            ) : (
              <Button
                working={connect.isPending && connect.variables.id === id}
                aria-label={formatMessage({ id: 'sign_on.connect.this' }, { provider: name })}
                onClick={() => connect.mutate({ id, name }, { onError: fault => complain(<Reason fault={fault} />) })}
              >
                <FormattedMessage id="sign_on.connect" />
              </Button>
            )}
          </li>
        ))}
      </ul>
    </MarginPart>
  )
}

const known = [
  'account_created',
  'code_failed',
  'address_change_started',
  'address_change_stopped',
  'address_changed',
  'confirm_failed',
  'made_admin',
  'password_changed',
  'password_link',
  'password_reset',
  'password_right',
  'password_stopped',
  'provider_added',
  'provider_changed',
  'provider_connected',
  'provider_disconnected',
  'provider_removed',
  'recovery_code_used',
  'recovery_codes_new',
  'second_step_off',
  'second_step_on',
  'session_ended',
  'sessions_ended',
  'setup_completed',
  'sign_in',
  'sign_in_failed',
  'sign_in_provider',
  'token_created',
  'token_revoked',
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
