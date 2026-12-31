import '../i18n/account'
import { useQuery } from '@tanstack/react-query'
import { useEffect, useState } from 'react'
import { flushSync } from 'react-dom'
import { FormattedMessage, useIntl } from 'react-intl'
import { ask, startAnew } from '../api/ask'
import { fieldOf, Form, useFields } from '../api/Form'
import type { SetupRequestBody } from '../api/gen/types'
import { useLink } from '../api/link'
import { queries } from '../api/queries'
import { Reason } from '../api/Reason'
import { RequestFault } from '../api/request'
import { NewPassword } from '../features/account/fields'
import { isAddress } from '../features/people'
import { WorkspaceFields } from '../features/workspaces'
import { Failed } from '../ui/Failed'
import { TextField } from '../ui/fields'
import { Loading } from '../ui/Loading'
import { Entrance, entranceTextClass } from './Entrance'

export function Setup() {
  const { formatMessage } = useIntl()
  const token = useLink()
  const { data, error, refetch } = useQuery(queries.setup)
  if (!data)
    return (
      <Entrance title={formatMessage({ id: 'setup.title' })}>
        {error ? (
          <Failed what={<FormattedMessage id="setup.failed" />} id={error instanceof RequestFault ? error.requestId : ''} onRetry={refetch}>
            <Reason fault={error} />
          </Failed>
        ) : (
          <Loading />
        )}
      </Entrance>
    )
  if (!data.open)
    return (
      <Entrance title={formatMessage({ id: 'setup.title' })}>
        <p className={`${entranceTextClass} mb-6`}>
          <FormattedMessage id="setup.closed" />
        </p>
        <a href="/sign-in">
          <FormattedMessage id="sign_in.action" />
        </a>
      </Entrance>
    )
  if (!token)
    return (
      <Entrance title={formatMessage({ id: 'setup.title' })}>
        <p className={entranceTextClass}>
          <FormattedMessage id="setup.no_link" values={{ command: <code>{command}</code> }} />
        </p>
      </Entrance>
    )
  return <Steps key={token} token={token} />
}

const command = 'taskpro admin setup-link'

type FirstPerson = Omit<SetupRequestBody, 'token'>

function Steps({ token }: { token: string }) {
  const { formatMessage } = useIntl()
  const [step, setStep] = useState<1 | 2>(1)
  const [mark] = useState(Math.random)
  const form = useFields<FirstPerson>({ name: '', email: '', password: '', workspace: { name: '', slug: '' } })
  const go = (next: 1 | 2) => {
    flushSync(() => setStep(next))
    form.setFocus(next === 1 ? 'name' : 'workspace.name')
  }
  // The second step has an entry in the history, so that "Back" of the browser leads to the first one. The entry holds only
  // a mark, never what was typed or the secret. It is another one after loading the page again, when the fields are empty.
  useEffect(() => {
    const move = (e: PopStateEvent) => {
      const next = e.state?.setup === mark ? 2 : 1
      if (next !== step) go(next)
    }
    addEventListener('popstate', move)
    return () => removeEventListener('popstate', move)
  })
  const problem = (email: string) => {
    if (!email.trim()) return formatMessage({ id: 'field.address.missing' })
    return isAddress(email.trim()) ? undefined : formatMessage({ id: 'field.address.wrong' })
  }
  const send = async (values: FirstPerson) => {
    if (step === 1) {
      history.pushState({ ...history.state, setup: mark }, '')
      return go(2)
    }
    try {
      await ask('POST /setup', { body: { token, ...values } })
    } catch (e) {
      if (!(e instanceof RequestFault)) throw e
      if (e.code === 'not_found') throw new RequestFault('validation_failed', 422, '', [{ field: 'token', code: 'ended', message: formatMessage({ id: 'setup.ended' }) }])
      // The form marks only fields that can be seen, and gives the first one the focus.
      if (e.fields.some(f => ['name', 'email', 'password'].includes(f.field))) {
        flushSync(() => setStep(1))
        history.back()
      }
      throw e
    }
    await startAnew(`/w/${values.workspace.slug}`)
  }
  return (
    <Entrance title={formatMessage({ id: `setup.step${step}` })}>
      <Form
        form={form}
        onSend={send}
        onCancel={step === 2 ? () => history.back() : undefined}
        cancel={<FormattedMessage id="setup.back" />}
        action={<FormattedMessage id={step === 1 ? 'setup.next' : 'setup.action'} />}
      >
        {step === 1 ? (
          <>
            <TextField
              label={formatMessage({ id: 'field.name' })}
              help={formatMessage({ id: 'field.name.help' })}
              autoComplete="name"
              {...fieldOf(form, 'name', formatMessage({ id: 'field.name.missing' }))}
            />
            <TextField
              label={formatMessage({ id: 'field.address' })}
              help={formatMessage({ id: 'setup.address.help' })}
              type="email"
              autoComplete="username"
              {...fieldOf(form, 'email', problem)}
            />
            <NewPassword form={form} name="password" label={formatMessage({ id: 'field.password' })} isFirst />
          </>
        ) : (
          <WorkspaceFields form={form} name="workspace.name" slug="workspace.slug" isNew />
        )}
      </Form>
    </Entrance>
  )
}
