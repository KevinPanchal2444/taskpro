import '../../i18n/account'
import { useMutation, useQueryClient, useSuspenseQuery } from '@tanstack/react-query'
import type { ReactNode } from 'react'
import { FormattedMessage, useIntl } from 'react-intl'
import { Area } from '../../api/Area'
import { ask } from '../../api/ask'
import { queries } from '../../api/queries'
import type { SessionItem } from '../../api/gen/types'
import { Button } from '../../ui/Button'
import { Empty } from '../../ui/Empty'
import { say } from '../../ui/messages'
import { Moment } from '../../ui/Moment'
import { MarginPart, rowWidthClass } from '../../ui/small'
import { Head } from './Frame'

export function Sessions() {
  const { formatMessage } = useIntl()
  return (
    <>
      <Head title={formatMessage({ id: 'account.sessions' })} />
      <Area failed={<FormattedMessage id="sessions.failed" />}>
        <List />
      </Area>
    </>
  )
}

function List() {
  const { formatMessage } = useIntl()
  const client = useQueryClient()
  const { data } = useSuspenseQuery(queries.sessions)
  const here = data.items.filter(s => s.current)
  const elsewhere = data.items.filter(s => !s.current)
  const nameOf = (s: SessionItem) => s.device || formatMessage({ id: 'sessions.unknown' })
  const end = useMutation({
    mutationFn: (s?: SessionItem) => (s ? ask('DELETE /me/sessions/{id}', { path: { id: s.id } }) : ask('DELETE /me/sessions')),
    onSuccess: async (_, s) => {
      document.querySelector<HTMLElement>('main')?.focus() // Its button goes away.
      await client.invalidateQueries({ queryKey: queries.sessions.queryKey })
      say(s ? <FormattedMessage id="sessions.ended" values={{ device: nameOf(s) }} /> : <FormattedMessage id="sessions.ended_all" />)
    },
  })
  const row = (s: SessionItem, button?: ReactNode) => (
    <li key={s.id} className={`${rowWidthClass} flex min-h-[3rem] items-center gap-3 px-2 py-1 max-medium:px-4`}>
      <span className="min-w-0 flex-1">
        {nameOf(s)}
        <span className="block text-muted">
          <FormattedMessage id="sessions.used" values={{ ip: s.ip, when: <Moment at={s.last_seen_at} /> }} />
        </span>
      </span>
      {button}
    </li>
  )
  return (
    <>
      <MarginPart margin={<FormattedMessage id="sessions.here" />}>{here.map(s => row(s))}</MarginPart>
      <MarginPart margin={<FormattedMessage id="sessions.elsewhere" />} as="div">
        {!elsewhere.length && <Empty text={<FormattedMessage id="sessions.none" />} />}
        <ul>
          {elsewhere.map(s =>
            row(
              s,
              <Button
                working={end.isPending && end.variables?.id === s.id}
                onClick={() => end.mutate(s)}
                aria-label={formatMessage({ id: 'sessions.end.this' }, { device: nameOf(s) })}
              >
                <FormattedMessage id="sign_out.action" />
              </Button>,
            ),
          )}
        </ul>
        {elsewhere.length > 0 && (
          <div className="px-2 pt-3 max-medium:px-4">
            <Button working={end.isPending && !end.variables} onClick={() => end.mutate(undefined)}>
              <FormattedMessage id="sessions.end_all" />
            </Button>
          </div>
        )}
      </MarginPart>
    </>
  )
}
