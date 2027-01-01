import { useQueryClient, useSuspenseQuery } from '@tanstack/react-query'
import { useEffect, useRef, useState } from 'react'
import { FormattedMessage, useIntl } from 'react-intl'
import { ask } from '../../api/ask'
import { fieldOf, Form, useFields } from '../../api/Form'
import type { TokenItem } from '../../api/gen/types'
import { queries } from '../../api/queries'
import { useChange } from '../../api/useChange'
import { Button } from '../../ui/Button'
import { CopyField } from '../../ui/CopyField'
import { Dialog } from '../../ui/Dialog'
import { SelectField, TextField } from '../../ui/fields'
import { say } from '../../ui/messages'
import { tokens } from './Tokens'

type Props = { open: boolean; onClose: () => void }
type Made = { token: string; workspace: string }

const back = () => document.querySelector<HTMLElement>('[data-new-token]')

export function NewToken({ open, onClose }: Props) {
  const client = useQueryClient()
  const [made, setMade] = useState<Made>()
  const close = () => {
    onClose()
    setMade(undefined) // it must not stay in memory
    void client.invalidateQueries({ queryKey: tokens.queryKey })
  }
  return (
    <Dialog title={<FormattedMessage id={made ? 'tokens.made' : 'tokens.new'} />} open={open} onClose={close} returnTo={back}>
      {made ? <ToKeep {...made} onDone={close} /> : <Fields onMade={setMade} onCancel={close} />}
    </Dialog>
  )
}

function Fields({ onMade, onCancel }: { onMade: (made: Made) => void; onCancel: () => void }) {
  const { formatMessage } = useIntl()
  const { workspaces } = useSuspenseQuery(queries.me).data
  const form = useFields({ name: '', workspace_id: workspaces[0]?.id ?? '', scope: 'read' as TokenItem['scope'], days: '90' })
  return (
    <Form
      form={form}
      onSend={async ({ days, ...rest }) => {
        const { token } = await ask('POST /me/tokens', { body: { ...rest, days: Number(days) } })
        onMade({ token, workspace: rest.workspace_id })
      }}
      action={<FormattedMessage id="tokens.make" />}
      onCancel={onCancel}
    >
      <TextField
        label={formatMessage({ id: 'tokens.name' })}
        help={formatMessage({ id: 'tokens.name.help' })}
        autoComplete="off"
        maxLength={80}
        {...fieldOf(form, 'name', formatMessage({ id: 'tokens.name.missing' }))}
      />
      <SelectField label={formatMessage({ id: 'tokens.workspace' })} help={formatMessage({ id: 'tokens.workspace.help' })} {...fieldOf(form, 'workspace_id')}>
        {workspaces.map(w => (
          <option key={w.id} value={w.id}>
            {w.name}
          </option>
        ))}
      </SelectField>
      <SelectField label={formatMessage({ id: 'tokens.scope' })} help={formatMessage({ id: 'tokens.scope.help' })} {...fieldOf(form, 'scope')}>
        {(['read', 'write', 'manage'] as const).map(scope => (
          <option key={scope} value={scope}>
            {formatMessage({ id: `tokens.scope.${scope}` })}
          </option>
        ))}
      </SelectField>
      <SelectField label={formatMessage({ id: 'tokens.days' })} {...fieldOf(form, 'days')}>
        {[7, 30, 90, 180, 365].map(days => (
          <option key={days} value={days}>
            {formatMessage({ id: 'tokens.days.many' }, { days })}
          </option>
        ))}
      </SelectField>
    </Form>
  )
}

function ToKeep({ token, workspace, onDone }: Made & { onDone: () => void }) {
  const { formatMessage } = useIntl()
  const first = useRef<HTMLParagraphElement>(null)
  useEffect(() => first.current?.focus(), []) // the field that had the focus is gone
  return (
    <>
      <p className="mt-3" tabIndex={-1} ref={first}>
        <FormattedMessage id="tokens.keep" />
      </p>
      <CopyField
        label={formatMessage({ id: 'tokens.token' })}
        value={token}
        name={formatMessage({ id: 'tokens.token.copy' })}
        copied={<FormattedMessage id="tokens.token.copied" />}
        notCopied={<FormattedMessage id="tokens.not_copied" />}
      />
      <CopyField
        label={formatMessage({ id: 'tokens.id' })}
        help={formatMessage({ id: 'tokens.id.help' })}
        value={workspace}
        name={formatMessage({ id: 'tokens.id.copy' })}
        copied={<FormattedMessage id="tokens.id.copied" />}
        notCopied={<FormattedMessage id="tokens.not_copied" />}
      />
      <div className="mt-6 flex justify-end">
        <Button kind="main" onClick={onDone}>
          <FormattedMessage id="tokens.done" />
        </Button>
      </div>
    </>
  )
}

export function RevokeToken({ token, open, onClose }: Props & { token: TokenItem }) {
  const client = useQueryClient()
  const form = useFields({})
  const revoke = useChange({
    mutationFn: () => ask('DELETE /me/tokens/{id}', { path: { id: token.id } }),
    onSuccess: async () => {
      await client.invalidateQueries({ queryKey: tokens.queryKey })
      onClose() // after its row is gone, which could otherwise take the focus with it
      say(<FormattedMessage id="tokens.revoked" values={{ name: token.name }} />)
    },
  })
  return (
    <Dialog
      title={<FormattedMessage id="tokens.revoke.title" />}
      open={open}
      onClose={onClose}
      returnTo={() => document.querySelector<HTMLElement>(`[data-token="${token.id}"]`) ?? back()}
    >
      <Form form={form} onSend={() => revoke.mutateAsync()} kind="delete" action={<FormattedMessage id="tokens.revoke" />} onCancel={onClose}>
        <p className="mt-3">
          <FormattedMessage id="tokens.revoke.text" values={{ name: token.name }} />
        </p>
      </Form>
    </Dialog>
  )
}
