import '../../i18n/state'
import { useQueryClient, useSuspenseInfiniteQuery } from '@tanstack/react-query'
import { FormattedMessage, useIntl } from 'react-intl'
import { Area } from '../../api/Area'
import { ask } from '../../api/ask'
import type { JobItem } from '../../api/gen/types'
import { Reason } from '../../api/Reason'
import { useChange } from '../../api/useChange'
import { Button } from '../../ui/Button'
import { Empty } from '../../ui/Empty'
import { complain, say } from '../../ui/messages'
import { Moment } from '../../ui/Moment'
import { MarginPart, rowWidthClass } from '../../ui/small'
import { keepFocus } from '../../ui/useKeptFocus'
import { More, TwoHead } from './parts'
import { adminQueries } from './queries'

/** What the server does in the background, as far as it has failed or still waits. */
export function Jobs() {
  return (
    <>
      <TwoHead of="state" />
      <Area failed={<FormattedMessage id="admin.jobs.not_loaded" />}>
        <List state="failed" />
        <List state="waiting" />
      </Area>
    </>
  )
}

function List({ state }: { state: 'failed' | 'waiting' }) {
  const list = useSuspenseInfiniteQuery(adminQueries.jobs(state))
  const all = list.data.pages.flatMap(p => p.items)
  return (
    <MarginPart margin={<FormattedMessage id={`admin.jobs.${state}`} />} as="div">
      {!all.length && <Empty text={<FormattedMessage id={`admin.jobs.${state}.none`} />} />}
      <ul>
        {all.map(j => (
          <Job key={j.id} job={j} isFailed={state === 'failed'} />
        ))}
      </ul>
      <More list={list} />
    </MarginPart>
  )
}

const known = ['clean_up', 'due_reminders', 'fan_out', 'mail_unread', 'make_thumbnail', 'purge_tasks', 'resume_imports', 'run_export', 'run_import', 'send_mail', 'watch_server'] as const

function Job({ job: { id, kind, mail, attempts, finished_at, next_at, fault }, isFailed }: { job: JobItem; isFailed: boolean }) {
  const { formatMessage } = useIntl()
  const client = useQueryClient()
  const is = known.find(k => k === kind)
  const name = is ? formatMessage({ id: `admin.job.${is}` }, { mail }) : formatMessage({ id: 'admin.job.other' }, { kind })
  const again = useChange({
    mutationFn: () => ask('POST /admin/jobs/{id}/retry', { path: { id } }),
    onSuccess: async () => {
      await client.invalidateQueries({ queryKey: ['admin', 'jobs'] })
      void client.invalidateQueries({ queryKey: adminQueries.status.queryKey })
      keepFocus('[data-again]')
      say(<FormattedMessage id="admin.jobs.again.done" />)
    },
    onError: fault => complain(<Reason fault={fault} changing />),
  })
  return (
    <li className={`${rowWidthClass} flex min-h-[3rem] items-center gap-3 px-2 py-2 max-medium:px-4`} data-job={kind}>
      <span className="min-w-0 flex-1 wrap-anywhere">
        {name}
        {fault && <span className="block">{fault}</span>}
        <span className="block text-muted">
          <FormattedMessage id={isFailed ? 'admin.jobs.ended' : 'admin.jobs.next'} values={{ tries: attempts, when: <Moment at={finished_at ?? next_at} /> }} />
        </span>
      </span>
      {isFailed && (
        <Button working={again.isPending} aria-label={formatMessage({ id: 'admin.jobs.again.this' }, { name })} data-again onClick={() => again.mutate()}>
          <FormattedMessage id="admin.jobs.again" />
        </Button>
      )}
    </li>
  )
}
