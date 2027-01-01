import { useQueryClient } from '@tanstack/react-query'
import { useEffect, useRef, useState } from 'react'
import { FormattedMessage, useIntl } from 'react-intl'
import { ask } from '../../api/ask'
import { fieldOf, Form, useFields } from '../../api/Form'
import type { WebhookItem } from '../../api/gen/types'
import { useChange } from '../../api/useChange'
import { Button } from '../../ui/Button'
import { CopyField } from '../../ui/CopyField'
import { Dialog } from '../../ui/Dialog'
import { TextField, TickBox } from '../../ui/fields'
import { say } from '../../ui/messages'
import { hostOf, webhooks } from './Webhooks'

type Props = { workspace: string; open: boolean; onClose: () => void }

const kinds = (area: string, what: string) => what.split(' ').map(w => `${area}.${w}`)

/** One box stands for several kinds of events. A script can choose each one by itself. */
const groups = {
  tasks: [...kinds('task', 'created updated deleted restored purged moved_out moved_in linked unlinked'), 'tasks.imported'],
  comments: kinds('comment', 'created updated deleted'),
  files: kinds('file', 'added removed'),
  settings: [...kinds('status', 'created updated deleted'), ...kinds('project', 'updated archived unarchived joined member_added member_changed member_removed')],
  members: kinds('member', 'joined role_changed removed'),
}
type Group = keyof typeof groups

export const menuOf = (hook?: WebhookItem) => () => document.querySelector<HTMLElement>(hook ? `[data-webhook="${hook.id}"]` : '[data-new-webhook]') ?? document.querySelector<HTMLElement>('[data-new-webhook]')

export function EditWebhook({ workspace, project, hook, open, onClose }: Props & { project?: string; hook?: WebhookItem }) {
  const [secret, setSecret] = useState<string>()
  const close = () => {
    onClose()
    setSecret(undefined) // it must not stay in memory
  }
  return (
    <Dialog title={<FormattedMessage id={secret ? 'webhooks.added' : hook ? 'webhooks.change' : 'webhooks.new'} />} open={open} onClose={close} returnTo={menuOf(hook)}>
      {secret ? <ToKeep secret={secret} onDone={close} /> : <Fields {...{ workspace, project, hook }} onSecret={setSecret} onClose={close} />}
    </Dialog>
  )
}

function Fields({ workspace, project, hook, onSecret, onClose }: Omit<Props, 'open'> & { project?: string; hook?: WebhookItem; onSecret: (secret: string) => void }) {
  const { formatMessage } = useIntl()
  const client = useQueryClient()
  const shown = (Object.keys(groups) as Group[]).filter(g => !project || g !== 'members')
  const had = (g: Group) => groups[g].filter(kind => hook?.event_kinds.includes(kind))
  const form = useFields({ url: hook?.url ?? '', ...(Object.fromEntries(shown.map(g => [g, hook ? had(g).length > 0 : g === 'tasks'])) as Record<Group, boolean>) })
  const save = useChange({
    gcTime: 0, // the secret must not stay in memory
    mutationFn: async ({ url, ...chosen }: { url: string } & Record<Group, boolean>) => {
      // What a script has chosen more finely stays as it is.
      const event_kinds = shown.flatMap(g => (!chosen[g] ? [] : had(g).length ? had(g) : groups[g]))
      if (hook) return void (await ask('PATCH /workspaces/{workspace_id}/webhooks/{id}', { path: { workspace_id: workspace, id: hook.id }, body: { url, event_kinds } }))
      return (await ask('POST /workspaces/{workspace_id}/webhooks', { path: { workspace_id: workspace }, body: { url, event_kinds, project_id: project } })).secret
    },
    onSuccess: async (secret, { url }) => {
      await client.invalidateQueries({ queryKey: webhooks(workspace, project).queryKey })
      if (secret) return onSecret(secret)
      onClose()
      say(<FormattedMessage id="webhooks.saved" values={{ host: hostOf(url) }} />)
    },
  })
  return (
    <Form form={form} onSend={save.mutateAsync} onCancel={onClose} action={<FormattedMessage id={hook ? 'webhooks.save' : 'webhooks.add'} />}>
      <TextField
        label={formatMessage({ id: 'webhooks.url' })}
        help={formatMessage({ id: 'webhooks.url.help' })}
        type="url"
        autoComplete="off"
        maxLength={2000}
        {...fieldOf(form, 'url', formatMessage({ id: 'webhooks.url.missing' }))}
      />
      <fieldset className="mt-4 min-w-0 border-0 p-0">
        <legend className="p-0 font-[500]">
          <FormattedMessage id="webhooks.kinds" />
        </legend>
        {shown.map(g => (
          <TickBox key={g} label={<FormattedMessage id={`webhooks.kinds.${g}`} />} {...fieldOf(form, g)} />
        ))}
      </fieldset>
    </Form>
  )
}

function ToKeep({ secret, onDone }: { secret: string; onDone: () => void }) {
  const { formatMessage } = useIntl()
  const first = useRef<HTMLParagraphElement>(null)
  useEffect(() => first.current?.focus(), []) // what had the focus is gone
  return (
    <>
      <p className="mt-3" tabIndex={-1} ref={first}>
        <FormattedMessage id="webhooks.secret.keep" />
      </p>
      <CopyField
        label={formatMessage({ id: 'webhooks.secret' })}
        value={secret}
        name={formatMessage({ id: 'webhooks.secret.copy' })}
        copied={<FormattedMessage id="webhooks.secret.copied" />}
        notCopied={<FormattedMessage id="webhooks.secret.not_copied" />}
      />
      <div className="mt-6 flex justify-end">
        <Button kind="main" onClick={onDone}>
          <FormattedMessage id="webhooks.done" />
        </Button>
      </div>
    </>
  )
}

export function NewSecret({ workspace, hook, open, onClose }: Props & { hook: WebhookItem }) {
  const form = useFields({})
  const [secret, setSecret] = useState<string>()
  const close = () => {
    onClose()
    setSecret(undefined)
  }
  const change = useChange({
    gcTime: 0,
    mutationFn: () => ask('POST /workspaces/{workspace_id}/webhooks/{id}/secret', { path: { workspace_id: workspace, id: hook.id } }),
    onSuccess: made => setSecret(made.secret),
  })
  return (
    <Dialog title={<FormattedMessage id="webhooks.secret.new" />} open={open} onClose={close} returnTo={menuOf(hook)}>
      {secret ? (
        <ToKeep secret={secret} onDone={close} />
      ) : (
        <Form form={form} onSend={() => change.mutateAsync()} action={<FormattedMessage id="webhooks.secret.make" />} onCancel={close}>
          <p className="mt-3">
            <FormattedMessage id="webhooks.secret.text" values={{ host: hostOf(hook.url) }} />
          </p>
        </Form>
      )}
    </Dialog>
  )
}

export function DeleteWebhook({ workspace, hook, open, onClose }: Props & { hook: WebhookItem }) {
  const client = useQueryClient()
  const form = useFields({})
  const remove = useChange({
    mutationFn: () => ask('DELETE /workspaces/{workspace_id}/webhooks/{id}', { path: { workspace_id: workspace, id: hook.id } }),
    onSuccess: async () => {
      await client.invalidateQueries({ queryKey: webhooks(workspace, hook.project_id ?? undefined).queryKey })
      onClose() // after its row is gone, which could otherwise take the focus with it
      say(<FormattedMessage id="webhooks.deleted" values={{ host: hostOf(hook.url) }} />)
    },
  })
  return (
    <Dialog title={<FormattedMessage id="webhooks.delete.title" />} open={open} onClose={onClose} returnTo={menuOf(hook)}>
      <Form form={form} onSend={() => remove.mutateAsync()} kind="delete" action={<FormattedMessage id="webhooks.delete" />} onCancel={onClose}>
        <p className="mt-3">
          <FormattedMessage id="webhooks.delete.text" values={{ host: hostOf(hook.url) }} />
        </p>
      </Form>
    </Dialog>
  )
}
