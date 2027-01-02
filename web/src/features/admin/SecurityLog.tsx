import '../../i18n/account'
import { useSuspenseInfiniteQuery } from '@tanstack/react-query'
import { useNavigate, useRouterState, useSearch } from '@tanstack/react-router'
import { useDeferredValue } from 'react'
import { FormattedMessage, useIntl } from 'react-intl'
import { Area } from '../../api/Area'
import { EventKind } from '../../api/EventKind'
import type { SecurityEntry } from '../../api/gen/types'
import { Button } from '../../ui/Button'
import { Empty } from '../../ui/Empty'
import { Day } from '../../ui/Moment'
import { MarginPart } from '../../ui/small'
import { DayField, dayOf } from '../tasks'
import { More, TwoHead } from './parts'
import { adminQueries, readFilter, type LogFilter } from './queries'

/** Sign-ins, and changes of accounts and settings. */
export function SecurityLog() {
  const filter = readFilter(useSearch({ from: '/admin/$page' }))
  const shown = useDeferredValue(filter) // the old list stays until the new one is there
  return (
    <>
      <TwoHead of="people" />
      <Area failed={<FormattedMessage id="admin.log.failed" />}>
        <Filter filter={filter} />
        <Entries filter={shown} />
      </Area>
    </>
  )
}

function Filter({ filter }: { filter: LogFilter }) {
  const { formatMessage } = useIntl()
  const navigate = useNavigate()
  // Another visit can bring other days, as in the audit log of a workspace.
  const visit = useRouterState({ select: s => s.resolvedLocation?.state.__TSR_index })
  const set = (part: LogFilter) => void navigate({ to: '/admin/$page', params: { page: 'security-log' }, search: { ...filter, ...part }, replace: true })
  return (
    <MarginPart margin={<FormattedMessage id="admin.title.security_log" />} as="div">
      <p className="max-w-[40rem] px-2 pt-3 max-medium:px-4">
        <FormattedMessage id="admin.log.text" />
      </p>
      <div className="flex flex-wrap gap-x-4 px-2 *:min-w-[11rem] max-medium:px-4">
        <DayField key={`from ${visit}`} label={formatMessage({ id: 'admin.log.from' })} day={filter.from} onDay={from => set({ from })} />
        <DayField key={`to ${visit}`} label={formatMessage({ id: 'admin.log.to' })} day={filter.to} onDay={to => set({ to })} />
      </div>
      {filter.person && (
        <div className="flex flex-wrap items-center gap-x-4 gap-y-2 px-2 max-medium:px-4" data-only>
          <Only filter={filter} person={filter.person} />
          <Button onClick={() => set({ person: undefined })}>
            <FormattedMessage id="admin.log.everybody" />
          </Button>
        </div>
      )}
    </MarginPart>
  )
}

/** The address holds only the id. The name stands in the entries. */
function Only({ filter, person }: { filter: LogFilter; person: string }) {
  const { data } = useSuspenseInfiniteQuery(adminQueries.log(useDeferredValue(filter)))
  const name = data.pages.flatMap(p => p.items).find(e => e.person?.id === person)?.person?.name
  return <p className="min-w-0 wrap-anywhere">{name ? <FormattedMessage id="admin.log.only" values={{ name }} /> : <FormattedMessage id="admin.log.only_one" />}</p>
}

function Entries({ filter }: { filter: LogFilter }) {
  const list = useSuspenseInfiniteQuery(adminQueries.log(filter))
  const all = list.data.pages.flatMap(p => p.items)
  if (!all.length)
    return (
      <MarginPart margin={null} as="div">
        <Empty text={<FormattedMessage id="admin.log.none" />} />
      </MarginPart>
    )
  return (
    <>
      {[...Map.groupBy(all, e => dayOf(e.at))].map(([day, entries]) => (
        <MarginPart key={day} margin={<Day day={day} />}>
          {entries.map(e => (
            <Entry key={e.id} entry={e} />
          ))}
        </MarginPart>
      ))}
      <MarginPart margin={null} as="div">
        <More list={list} />
      </MarginPart>
    </>
  )
}

const settings = ['name', 'who_creates_workspaces', 'security_log_days', 'min_password_length', 'password_sign_in', 'totp_required'] as const

function Entry({ entry: { at, kind, person, actor, device, ip, changes } }: { entry: SecurityEntry }) {
  const { formatDate, formatTime } = useIntl()
  const date = new Date(at)
  const from = [device, ip].filter(Boolean).join(', ')
  const changed = (changes ?? {}) as Record<string, [unknown, unknown]>
  return (
    <li className="flex max-w-[56rem] items-baseline gap-4 px-2 py-2 max-medium:px-4" data-logged={kind}>
      <time dateTime={at} title={formatDate(date, { dateStyle: 'full', timeStyle: 'long' })} className="min-w-[3.5rem] shrink-0 text-muted tabular-nums">
        {formatTime(date)}
      </time>
      <span className="min-w-0 flex-1 wrap-anywhere">
        {person ? person.name : <FormattedMessage id="admin.log.nobody" />}
        <span className="block">
          <EventKind kind={kind} />
        </span>
        {settings
          .filter(s => s in changed)
          .map(s => (
            <span key={s} className="block">
              <FormattedMessage id={`admin.changed.${s}`} values={{ old: String(changed[s]![0]), now: String(changed[s]![1]) }} />
            </span>
          ))}
        {actor && (
          <span className="block text-muted">
            <FormattedMessage id="admin.log.by" values={{ name: actor.name }} />
          </span>
        )}
        {from && <span className="block text-small text-muted">{from}</span>}
      </span>
    </li>
  )
}
