import '../../i18n/account'
import '../../i18n/people'
import '../../i18n/search'
import '../../i18n/work'
import { useQueryClient, useSuspenseQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { useRef, useState } from 'react'
import { FormattedMessage, useIntl } from 'react-intl'
import { ask } from '../../api/ask'
import { fieldOf, Form, useFields, useSettings } from '../../api/Form'
import { queries } from '../../api/queries'
import { Reason } from '../../api/Reason'
import { RequestFault } from '../../api/request'
import { useChange } from '../../api/useChange'
import { useDialog } from '../../api/useDialog'
import type { ProfileWorkspace } from '../../api/gen/types'
import { Button, buttonLooks } from '../../ui/Button'
import { Empty } from '../../ui/Empty'
import { TextField, Wrong } from '../../ui/fields'
import { say } from '../../ui/messages'
import { Face, formClass, MarginPart } from '../../ui/small'
import { SingleKeysSwitch } from '../commands'
import { Head, pictureOf } from './Frame'
import { MyData } from './MyData'

const zones = Intl.supportedValuesOf('timeZone')

export function Profile() {
  const { formatMessage } = useIntl()
  return (
    <>
      <Head title={formatMessage({ id: 'account.profile' })} />
      <MarginPart margin={<FormattedMessage id="profile.about" />} as="div">
        <About />
      </MarginPart>
      <MarginPart margin={<FormattedMessage id="profile.picture" />} as="div">
        <Picture />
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
      <MyData />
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

const largestPicture = 20e6 // as the server has it

function Picture() {
  const { formatMessage } = useIntl()
  const client = useQueryClient()
  const { data: me } = useSuspenseQuery(queries.me)
  const input = useRef<HTMLInputElement>(null)
  const choose = useRef<HTMLButtonElement>(null)
  const change = useChange({
    mutationFn: async (file?: File) => {
      if (file && file.size > largestPicture) throw new RequestFault('too_large')
      return file ? ask('PUT /me/avatar', { body: file }) : ask('DELETE /me/avatar')
    },
    onSuccess: async (_, file) => {
      await client.invalidateQueries({ queryKey: queries.me.queryKey, exact: true })
      void client.invalidateQueries({ queryKey: ['workspace'], predicate: q => ['people', 'members'].includes(q.queryKey[2] as string) })
      say(<FormattedMessage id={file ? 'profile.picture.saved' : 'profile.picture.removed'} />)
    },
  })
  const isTooLarge = change.error instanceof RequestFault && change.error.code === 'too_large'
  return (
    <div className={formClass}>
      <div className="flex flex-wrap items-center gap-3 pt-3">
        <Face isLarge name={me.name} picture={pictureOf(me)} />
        <input
          ref={input}
          type="file"
          accept="image/png,image/jpeg,image/gif,image/webp"
          hidden
          aria-label={formatMessage({ id: 'profile.picture' })}
          onChange={e => {
            const [file] = e.target.files!
            if (file) change.mutate(file)
            e.target.value = '' // so that the same one can be chosen again
          }}
        />
        <Button ref={choose} working={change.isPending} onClick={() => input.current!.click()}>
          <FormattedMessage id="profile.picture.choose" />
        </Button>
        {me.avatar && !change.isPending && (
          <Button
            onClick={() => {
              change.mutate(undefined)
              choose.current!.focus() // this button goes with the picture
            }}
          >
            <FormattedMessage id="profile.picture.remove" />
          </Button>
        )}
      </div>
      <p className="pt-2 text-small text-muted">
        <FormattedMessage id="profile.picture.help" />
      </p>
      <div role="alert" className="*:px-0 *:pt-2 *:pb-0">
        {change.error && <Wrong>{isTooLarge ? <FormattedMessage id="profile.picture.too_large" /> : <Reason fault={change.error} changing />}</Wrong>}
      </div>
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
                {w.custom_role ? w.custom_role.name : <FormattedMessage id={`role.${w.role}`} />}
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
