import '../../i18n/account'
import '../../i18n/work'
import { useQueryClient, useSuspenseQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { useState } from 'react'
import { FormattedMessage, useIntl } from 'react-intl'
import { ask } from '../../api/ask'
import { fieldOf, Form, useFields, useSettings } from '../../api/Form'
import { queries } from '../../api/queries'
import { useChange } from '../../api/useChange'
import { useDialog } from '../../api/useDialog'
import type { ProfileWorkspace } from '../../api/gen/types'
import { Button, buttonLooks } from '../../ui/Button'
import { Empty } from '../../ui/Empty'
import { TextField } from '../../ui/fields'
import { say } from '../../ui/messages'
import { formClass, MarginPart } from '../../ui/small'
import { SingleKeysSwitch } from '../commands'
import { Head } from './Frame'

const zones = Intl.supportedValuesOf('timeZone')

export function Profile() {
  const { formatMessage } = useIntl()
  return (
    <>
      <Head title={formatMessage({ id: 'account.profile' })} />
      <MarginPart margin={<FormattedMessage id="profile.about" />} as="div">
        <About />
      </MarginPart>
      <MarginPart margin={<FormattedMessage id="field.address" />} as="div">
        <Address />
      </MarginPart>
      <MarginPart margin={<FormattedMessage id="keys.name" />} as="div">
        <div className={formClass}>
          <SingleKeysSwitch />
        </div>
      </MarginPart>
      <Workspaces />
    </>
  )
}

function About() {
  const { formatMessage } = useIntl()
  const client = useQueryClient()
  const { data: me } = useSuspenseQuery(queries.me)
  const { form, typed } = useSettings({ name: me.name, timezone: me.timezone })
  const save = useChange({
    mutationFn: (body: { name?: string; timezone?: string }) => ask('PATCH /me', { body }),
    onSuccess: now => {
      client.setQueryData(queries.me.queryKey, now)
      say(<FormattedMessage id="profile.saved" />)
    },
  })
  return (
    <div className={formClass}>
      <Form form={form} onSend={values => save.mutateAsync(typed(values))} action={<FormattedMessage id="profile.save" />}>
        <TextField label={formatMessage({ id: 'field.name' })} autoComplete="name" {...fieldOf(form, 'name', formatMessage({ id: 'field.name.missing' }))} />
        <TextField
          label={formatMessage({ id: 'field.timezone' })}
          help={formatMessage({ id: 'field.timezone.help' })}
          suggestions={zones}
          {...fieldOf(form, 'timezone', formatMessage({ id: 'field.timezone.missing' }))}
        />
      </Form>
    </div>
  )
}

function Address() {
  const { formatMessage } = useIntl()
  const { data: me } = useSuspenseQuery(queries.me)
  const [sentTo, setSentTo] = useState('')
  const form = useFields({ email: '' })
  const change = useChange({
    mutationFn: (body: { email: string }) => ask('POST /me/email', { body }),
    onSuccess: (_, { email }) => {
      form.reset()
      setSentTo(email.trim())
    },
  })
  return (
    <div className={formClass}>
      <p className="pt-3">
        <FormattedMessage id="address.now" values={{ address: <strong>{me.email}</strong> }} />
      </p>
      <Form form={form} onSend={change.mutateAsync} action={<FormattedMessage id="address.change" />}>
        <TextField
          label={formatMessage({ id: 'address.new' })}
          help={formatMessage({ id: 'address.new.help' })}
          type="email"
          autoComplete="email"
          {...fieldOf(form, 'email', formatMessage({ id: 'field.address.missing' }))}
        />
      </Form>
      <p role="status" className="pt-3">
        {sentTo && <FormattedMessage id="address.sent" values={{ address: sentTo }} />}
      </p>
    </div>
  )
}

function Workspaces() {
  const { formatMessage } = useIntl()
  const { data: me } = useSuspenseQuery(queries.me)
  const [leaving, setLeaving] = useState<{ workspace: ProfileWorkspace; open: boolean }>()
  const dialog = useDialog(() => import('./Leave').then(m => m.Leave))
  const leave = (workspace: ProfileWorkspace) => {
    setLeaving({ workspace, open: true })
    void dialog.load()
  }
  return (
    <>
      <MarginPart margin={<FormattedMessage id="workspace.list" />} as={me.workspaces.length ? 'ul' : 'div'}>
        {me.workspaces.map(w => (
          <li key={w.id} className="flex min-h-[3rem] items-center gap-3 px-2 max-medium:px-4">
            <span className="min-w-0 flex-1">
              <Link to="/w/$slug" params={{ slug: w.slug }}>
                {w.name}
              </Link>
              <span className="block text-muted">
                <FormattedMessage id={`role.${w.role}`} />
              </span>
            </span>
            <Button
              working={dialog.isLoading && leaving?.workspace.id === w.id}
              onClick={() => leave(w)}
              aria-label={formatMessage({ id: 'workspace.leave.this' }, { name: w.name })}
            >
              <FormattedMessage id="workspace.leave" />
            </Button>
          </li>
        ))}
        {!me.workspaces.length && (
          <Empty text={<FormattedMessage id={me.can_create_workspaces ? 'workspace.none.new' : 'workspace.none'} />}>
            {me.can_create_workspaces && (
              <Link to="/w/new" className={buttonLooks.normal}>
                <FormattedMessage id="workspace.new" />
              </Link>
            )}
          </Empty>
        )}
      </MarginPart>
      {leaving && dialog.show({ ...leaving, onClose: () => setLeaving({ ...leaving, open: false }) })}
    </>
  )
}
