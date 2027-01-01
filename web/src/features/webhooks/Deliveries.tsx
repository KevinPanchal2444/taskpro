import { useQuery, useQueryClient } from '@tanstack/react-query'
import { FormattedMessage, useIntl } from 'react-intl'
import { ask } from '../../api/ask'
import type { Delivery, WebhookItem } from '../../api/gen/types'
import { Reason } from '../../api/Reason'
import { useChange } from '../../api/useChange'
import { Button } from '../../ui/Button'
import { Dialog } from '../../ui/Dialog'
import { Loading } from '../../ui/Loading'
import { complain } from '../../ui/messages'
import { Moment } from '../../ui/Moment'
import { menuOf } from './WebhookDialogs'
import { hostOf } from './Webhooks'

const problems = ['refused', 'redirect', 'no_answer', 'slow', 'blocked', 'certificate', 'sealed', 'too_many', 'off', 'hidden'] as const

type Props = { workspace: string; hook: WebhookItem; open: boolean; onClose: () => void }

/** The newest messages to one address, and what became of them. */
export function Deliveries({ workspace, hook, open, onClose }: Props) {
  return (
    <Dialog wide title={<FormattedMessage id="webhooks.sent.title" values={{ host: hostOf(hook.url) }} />} open={open} onClose={onClose} returnTo={menuOf(hook)}>
      <List workspace={workspace} hook={hook} />
      <div className="mt-4 flex justify-end">
        <Button onClick={onClose}>
          <FormattedMessage id="webhooks.close" />
        </Button>
      </div>
    </Dialog>
  )
}

function List({ workspace, hook }: Pick<Props, 'workspace' | 'hook'>) {
  const client = useQueryClient()
  const path = { workspace_id: workspace, id: hook.id }
  const queryKey = ['workspace', workspace, 'deliveries', hook.id]
  const { data, error } = useQuery({
    queryKey,
    queryFn: async ({ signal }) => (await ask('GET /workspaces/{workspace_id}/webhooks/{id}/deliveries', { signal, path })).items,
    refetchInterval: 3000, // what becomes of a message is no event
  })
  const again = useChange({
    mutationFn: (delivery_id: string) => ask('POST /workspaces/{workspace_id}/webhooks/{id}/deliveries/{delivery_id}/retry', { path: { ...path, delivery_id } }),
    onSettled: () => client.invalidateQueries({ queryKey }),
    onError: fault => complain(<Reason fault={fault} changing />),
  })
  if (error && !data) return <p className="px-2 pt-3"><Reason fault={error} /></p>
  if (!data) return <Loading />
  if (!data.length)
    return (
      <p className="px-2 pt-3">
        <FormattedMessage id="webhooks.sent.none" />
      </p>
    )
  return (
    <ul className="mt-2" tabIndex={-1}>
      {data.map(d => (
        <Row key={d.id} of={d} mayRepeat={hook.enabled} onRepeat={() => again.mutate(d.id)} />
      ))}
    </ul>
  )
}

function Row({ of: { event_kind, state, attempts, response_status, problem, created_at, next_at }, mayRepeat, onRepeat }: { of: Delivery; mayRepeat: boolean; onRepeat: () => void }) {
  const { formatMessage } = useIntl()
  const why = problems.find(p => p === problem) ?? 'internal'
  return (
    <li className="flex min-h-[3rem] items-center gap-3 px-2 py-1" data-delivery={state}>
      <span className="min-w-0 flex-1 wrap-anywhere">
        <code>{event_kind}</code>
        <span className="block text-muted" role="status">
          <Moment at={created_at} /> · <FormattedMessage id={state === 'waiting' && attempts ? 'webhooks.state.again' : `webhooks.state.${state}`} values={{ count: attempts, when: next_at && <Moment at={next_at} /> }} />
          {problem && (
            <>
              {' '}
              <FormattedMessage id={`webhooks.problem.${why}`} values={{ status: response_status }} />
            </>
          )}
        </span>
      </span>
      {state !== 'waiting' && mayRepeat && (
        <Button onClick={onRepeat} aria-label={formatMessage({ id: 'webhooks.repeat.this' }, { kind: event_kind })}>
          <FormattedMessage id="webhooks.repeat" />
        </Button>
      )}
    </li>
  )
}
