import '../../i18n/account'
import { useQuery } from '@tanstack/react-query'
import { useEffect, useRef, useState } from 'react'
import { FormattedMessage, useIntl } from 'react-intl'
import { ask } from '../../api/ask'
import { fieldOf, Form, useFields } from '../../api/Form'
import type { SignedInBody, TotpSecretBody } from '../../api/gen/types'
import { Reason } from '../../api/Reason'
import { RequestFault } from '../../api/request'
import { Button } from '../../ui/Button'
import { Wrong, TextField } from '../../ui/fields'
import { complain, say } from '../../ui/messages'

type Needs = SignedInBody['needs']
type Props = {
  needs: Exclude<Needs, 'nothing'>
  onSignedIn: () => Promise<unknown>
  /** The password has to be entered once more. `why` is a sentence of the server, or nothing if the person wants it. */
  onAgain: (why?: string) => void
}

/** What somebody sees between the password and being signed in: a question for the code, or the set-up of it. */
export function SecondStep({ needs, onSignedIn, onAgain }: Props) {
  const send = async (code: string) => {
    try {
      return (await ask('POST /auth/totp', { body: { code } })).recovery_codes
    } catch (e) {
      const ended = e instanceof RequestFault && e.fields.find(f => f.code === 'again')
      if (!ended) throw e
      onAgain(ended.message)
    }
  }
  const back = () => {
    onAgain()
    void ask('DELETE /auth/totp').catch(() => {}) // otherwise it ends by itself after ten minutes
  }
  if (needs === 'set_up')
    return (
      <>
        <p className="mt-6">
          <FormattedMessage id="second_step.demanded" />
        </p>
        <SetUp begin={() => ask('POST /auth/totp/set-up')} activate={send} onDone={onSignedIn} onCancel={back} />
      </>
    )
  return <EnterCode onSend={async code => (await send(code)) !== undefined && onSignedIn()} onCancel={back} />
}

function EnterCode({ onSend, onCancel }: { onSend: (code: string) => Promise<unknown>; onCancel: () => void }) {
  const { formatMessage } = useIntl()
  const [isRecovery, setIsRecovery] = useState(false)
  const form = useFields({ code: '' })
  return (
    <>
      <Form form={form} onSend={({ code }) => onSend(code)} action={<FormattedMessage id="sign_in.action" />} onCancel={onCancel} cancel={<FormattedMessage id="second_step.back" />}>
        <p className="mt-6">
          <FormattedMessage id={isRecovery ? 'second_step.ask.recovery' : 'second_step.ask'} />
        </p>
        <TextField
          key={String(isRecovery)}
          // eslint-disable-next-line jsx-a11y/no-autofocus -- the field that had the focus is gone
          autoFocus
          label={formatMessage({ id: isRecovery ? 'second_step.recovery_code' : 'second_step.code' })}
          autoComplete={isRecovery ? 'off' : 'one-time-code'}
          inputMode={isRecovery ? 'text' : 'numeric'}
          {...fieldOf(form, 'code', formatMessage({ id: 'second_step.code.missing' }))}
        />
      </Form>
      <div className="mt-6">
        <Button
          onClick={() => {
            form.reset()
            setIsRecovery(!isRecovery)
          }}
        >
          <FormattedMessage id={isRecovery ? 'second_step.use_app' : 'second_step.use_recovery'} />
        </Button>
      </div>
    </>
  )
}

type SetUpProps = {
  begin: () => Promise<TotpSecretBody>
  /** Gives the recovery codes, or nothing if the set-up is over. */
  activate: (code: string) => Promise<string[] | null | undefined>
  onDone: () => unknown
  onCancel: () => void
}

/** The secret for the app, then a first code, then the recovery codes. */
export function SetUp({ begin, activate, onDone, onCancel }: SetUpProps) {
  const { formatMessage } = useIntl()
  const [codes, setCodes] = useState<string[]>()
  const offered = useQuery({ queryKey: ['me', 'totp', 'offered'], queryFn: begin, staleTime: Infinity, gcTime: 0, retry: false })
  const form = useFields({ code: '' })
  if (codes) return <RecoveryCodes codes={codes} onDone={onDone} />
  if (offered.error)
    return (
      <>
        <div role="alert" className="*:items-start *:px-0 *:pt-3">
          <Wrong>
            <Reason fault={offered.error} />
          </Wrong>
        </div>
        <Button onClick={onCancel}>
          <FormattedMessage id="second_step.back" />
        </Button>
      </>
    )
  if (!offered.data) return <div className="min-h-[24rem]" aria-busy="true" />
  const { secret, address, qr, qr_size: size } = offered.data
  const copy = () =>
    navigator.clipboard.writeText(secret).then(
      () => say(<FormattedMessage id="second_step.key.copied" />),
      () => complain(<FormattedMessage id="second_step.not_copied" />),
    )
  return (
    <Form
      form={form}
      onSend={async ({ code }) => setCodes((await activate(code)) ?? undefined)}
      action={<FormattedMessage id="second_step.switch_on" />}
      onCancel={onCancel}
    >
      <p className="mt-3">
        <FormattedMessage id="second_step.scan" />
      </p>
      {/* Around it must be four free squares. */}
      <svg role="img" aria-label={formatMessage({ id: 'second_step.picture' })} viewBox={`-4 -4 ${size + 8} ${size + 8}`} shapeRendering="crispEdges" className="mt-4 size-[12.5rem] max-w-full rounded-control">
        {/* eslint-disable-next-line no-restricted-syntax -- a camera reads it, and not every one reads other colours */}
        <rect x="-4" y="-4" width={size + 8} height={size + 8} fill="white" />
        {/* eslint-disable-next-line no-restricted-syntax -- as above */}
        <path d={qr} fill="black" />
      </svg>
      <p className="mt-4">
        <FormattedMessage id="second_step.key" />
      </p>
      <p className="mt-1 wrap-anywhere" translate="no">
        <code>{secret.match(/.{1,4}/g)!.join(' ')}</code>
      </p>
      <div className="mt-3 flex flex-wrap items-center gap-3">
        <Button onClick={copy}>
          <FormattedMessage id="second_step.key.copy" />
        </Button>
        <a href={address}>
          <FormattedMessage id="second_step.open_app" />
        </a>
      </div>
      <TextField
        label={formatMessage({ id: 'second_step.first_code' })}
        autoComplete="one-time-code"
        inputMode="numeric"
        {...fieldOf(form, 'code', formatMessage({ id: 'second_step.code.missing' }))}
      />
    </Form>
  )
}

const plain = (code: string) => code.toLowerCase().replace(/[\s-]/g, '')

/** They are shown only now. Whoever goes on has to enter one, so that nobody presses this away without keeping them. */
export function RecoveryCodes({ codes, onDone }: { codes: string[]; onDone: () => unknown }) {
  const { formatMessage } = useIntl()
  const form = useFields({ kept: '' })
  const first = useRef<HTMLParagraphElement>(null)
  useEffect(() => first.current!.focus(), []) // the field that had the focus is gone
  const text = `${formatMessage({ id: 'second_step.codes.file' }, { host: location.host })}\n\n${codes.join('\n')}\n`
  const copy = () =>
    navigator.clipboard.writeText(text).then(
      () => say(<FormattedMessage id="second_step.codes.copied" />),
      () => complain(<FormattedMessage id="second_step.not_copied" />),
    )
  const download = () => {
    const link = document.createElement('a')
    link.href = URL.createObjectURL(new Blob([text], { type: 'text/plain' }))
    link.download = formatMessage({ id: 'second_step.codes.file_name' })
    link.click()
    setTimeout(() => URL.revokeObjectURL(link.href), 60_000)
  }
  const problem = (kept: string) => (codes.some(c => plain(c) === plain(kept)) ? undefined : formatMessage({ id: 'second_step.codes.not_one' }))
  return (
    <Form form={form} onSend={async () => onDone()} action={<FormattedMessage id="second_step.codes.done" />}>
      <div data-print-alone>
        <p className="mt-3" tabIndex={-1} ref={first}>
          <FormattedMessage id="second_step.codes.text" />
        </p>
        <p className="mt-3 hidden print:block">{location.host}</p>
        <ul className="mt-4 grid grid-cols-2 gap-x-6 gap-y-1 max-medium:grid-cols-1" translate="no">
          {codes.map(c => (
            <li key={c}>
              <code>{c}</code>
            </li>
          ))}
        </ul>
      </div>
      <div className="mt-4 flex flex-wrap gap-2">
        <Button onClick={download}>
          <FormattedMessage id="second_step.codes.download" />
        </Button>
        <Button onClick={copy}>
          <FormattedMessage id="second_step.codes.copy" />
        </Button>
        <Button onClick={() => window.print()}>
          <FormattedMessage id="second_step.codes.print" />
        </Button>
      </div>
      <TextField
        label={formatMessage({ id: 'second_step.codes.one' })}
        help={formatMessage({ id: 'second_step.codes.one.help' })}
        autoComplete="off"
        {...fieldOf(form, 'kept', problem)}
      />
    </Form>
  )
}
