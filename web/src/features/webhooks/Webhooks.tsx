import '../../i18n/webhooks'
import { queryOptions, useQueryClient, useSuspenseQuery } from '@tanstack/react-query'
import { useState } from 'react'
import { FormattedMessage, useIntl } from 'react-intl'
import { ask } from '../../api/ask'
import type { WebhookItem } from '../../api/gen/types'
import { Reason } from '../../api/Reason'
import { useChange } from '../../api/useChange'
import { useDialog } from '../../api/useDialog'
import { Button } from '../../ui/Button'
import { Icon } from '../../ui/Icon'
import { Menu, MenuItem, MenuLine } from '../../ui/Menu'
import { complain, say } from '../../ui/messages'
import { Moment } from '../../ui/Moment'
import { MarginPart } from '../../ui/small'
import { rowButtonClass, rowClass } from '../projects'

// Not among the other queries, which every page loads.
export const webhooks = (workspace: string, project?: string) =>
  queryOptions({
    queryKey: ['workspace', workspace, 'webhooks', project ?? null],
    queryFn: async ({ signal }) => (await ask('GET /workspaces/{workspace_id}/webhooks', { signal, path: { workspace_id: workspace }, query: project ? { project_id: project } : {} })).items,
  })

type Opened = 'edit' | 'secret' | 'delete' | 'sent'

/** The addresses that are told what happens in a project, or without one in all projects that are open to the workspace. */
export function Webhooks({ workspace, project }: { workspace: string; project?: string }) {
  const { data } = useSuspenseQuery(webhooks(workspace, project))
  const client = useQueryClient()
  const [open, setOpen] = useState<Opened>()
  const [hook, setHook] = useState<WebhookItem>()
  const dialogs = {
    edit: useDialog(() => import('./WebhookDialogs').then(m => m.EditWebhook)),
    secret: useDialog(() => import('./WebhookDialogs').then(m => m.NewSecret)),
    delete: useDialog(() => import('./WebhookDialogs').then(m => m.DeleteWebhook)),
    sent: useDialog(() => import('./Deliveries').then(m => m.Deliveries)),
  }
  const begin = (what: Opened, hook?: WebhookItem) => {
    setHook(hook)
    setOpen(what)
    void dialogs[what].load()
  }
  const change = useChange({
    mutationFn: ({ id, enabled }: WebhookItem) => ask('PATCH /workspaces/{workspace_id}/webhooks/{id}', { path: { workspace_id: workspace, id }, body: { enabled: !enabled } }),
    onSuccess: async (_, { url, enabled }) => {
      await client.invalidateQueries({ queryKey: webhooks(workspace, project).queryKey })
      say(<FormattedMessage id={enabled ? 'webhooks.off.done' : 'webhooks.on.done'} values={{ host: hostOf(url) }} />)
    },
    onError: fault => complain(<Reason fault={fault} changing />),
  })
  const test = useChange({
    mutationFn: ({ id }: WebhookItem) => ask('POST /workspaces/{workspace_id}/webhooks/{id}/test', { path: { workspace_id: workspace, id } }),
    onSuccess: async (_, hook) => {
      await client.invalidateQueries({ queryKey: ['workspace', workspace, 'deliveries', hook.id] })
      begin('sent', hook)
    },
    onError: fault => complain(<Reason fault={fault} changing />),
  })
  const common = { workspace, onClose: () => setOpen(undefined) }
  return (
    <MarginPart margin={<FormattedMessage id="webhooks.title" />} as="div">
      <p className="max-w-[40rem] px-2 pt-3 max-medium:px-4">
        <FormattedMessage id={project ? 'webhooks.text.project' : 'webhooks.text'} values={{ page: words => <a href="/api/docs#receive">{words}</a> }} />
      </p>
      <ul className="mt-2">
        {data.map(w => (
          <Row key={w.id} hook={w}>
            <MenuItem icon="gear" onPick={() => begin('edit', w)}>
              <FormattedMessage id="webhooks.change" />
            </MenuItem>
            <MenuItem icon="envelope-simple" onPick={() => begin('sent', w)}>
              <FormattedMessage id="webhooks.sent" />
            </MenuItem>
            <MenuItem icon="rocket" onPick={() => test.mutate(w)}>
              <FormattedMessage id="webhooks.test" />
            </MenuItem>
            <MenuItem icon="lock-simple" onPick={() => begin('secret', w)}>
              <FormattedMessage id="webhooks.secret.new" />
            </MenuItem>
            <MenuItem icon={w.enabled ? 'x' : 'check'} onPick={() => change.mutate(w)}>
              <FormattedMessage id={w.enabled ? 'webhooks.off' : 'webhooks.on'} />
            </MenuItem>
            <MenuLine />
            <MenuItem icon="trash" onPick={() => begin('delete', w)}>
              <FormattedMessage id="webhooks.delete" />
            </MenuItem>
          </Row>
        ))}
      </ul>
      <div className="mt-2 px-2 max-medium:px-4">
        <Button data-new-webhook working={dialogs.edit.isLoading && !hook} onClick={() => begin('edit')}>
          <FormattedMessage id="webhooks.new" />
        </Button>
      </div>
      {dialogs.edit.show({ ...common, project, hook, open: open === 'edit' })}
      {hook && dialogs.secret.show({ ...common, hook, open: open === 'secret' })}
      {hook && dialogs.delete.show({ ...common, hook, open: open === 'delete' })}
      {hook && dialogs.sent.show({ ...common, hook, open: open === 'sent' })}
    </MarginPart>
  )
}

export const hostOf = (url: string) => (URL.canParse(url) ? new URL(url).host : url)

function Row({ hook: { id, url, enabled, failing_since }, children }: { hook: WebhookItem; children: React.ReactNode }) {
  const { formatMessage } = useIntl()
  return (
    <li className={rowClass} data-person-row>
      <span className="min-w-0 flex-1 wrap-anywhere">
        {url}
        <span className="block text-muted">
          {enabled && failing_since ? <FormattedMessage id="webhooks.failing" values={{ when: <Moment at={failing_since} /> }} /> : <FormattedMessage id={enabled ? 'webhooks.is_on' : 'webhooks.is_off'} />}
        </span>
      </span>
      <Menu
        name={hostOf(url)}
        align="end"
        trigger={
          <button type="button" className={rowButtonClass} aria-label={formatMessage({ id: 'webhooks.menu' }, { url })} data-webhook={id}>
            <Icon name="dots-three" />
          </button>
        }
      >
        {children}
      </Menu>
    </li>
  )
}
