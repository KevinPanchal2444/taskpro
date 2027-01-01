import '../../i18n/audit'
import '../../i18n/people'
import '../../i18n/roles'
import { infiniteQueryOptions, useSuspenseInfiniteQuery, useSuspenseQuery } from '@tanstack/react-query'
import { useNavigate, useRouterState } from '@tanstack/react-router'
import { useDeferredValue, useState } from 'react'
import { FormattedMessage, useIntl } from 'react-intl'
import { Area } from '../../api/Area'
import { ask } from '../../api/ask'
import type { AuditEntry, WorkspaceBody } from '../../api/gen/types'
import { queries } from '../../api/queries'
import { Button } from '../../ui/Button'
import { Empty } from '../../ui/Empty'
import { SelectField, TextField } from '../../ui/fields'
import { Day } from '../../ui/Moment'
import { MarginPart } from '../../ui/small'
import { areas, dayOf, lastDay, queryOf, type AuditFilter } from './filters'
import { Says } from './Says'
import { sentencesOf } from './sentences'

const audit = (workspace: string, filter: AuditFilter) =>
  infiniteQueryOptions({
    queryKey: ['workspace', workspace, 'audit', filter],
    queryFn: ({ signal, pageParam }) => ask('GET /workspaces/{workspace_id}/audit', { signal, path: { workspace_id: workspace }, query: { ...queryOf(filter), ...(pageParam && { cursor: pageParam }) } }),
    initialPageParam: '',
    getNextPageParam: last => last.next_cursor,
  })

/** Who has changed what in the workspace, and from where. Nobody can change it. */
export function Audit({ workspace, filter }: { workspace: WorkspaceBody; filter: AuditFilter }) {
  // While a list with another filter loads, the old one stays and not the grey shapes.
  const shown = useDeferredValue(filter)
  return (
    <Area failed={<FormattedMessage id="audit.failed" />}>
      <Filter workspace={workspace} filter={filter} />
      <div aria-busy={shown !== filter}>
        <Entries workspace={workspace.id} filter={shown} />
      </div>
    </Area>
  )
}

function Filter({ workspace, filter }: { workspace: WorkspaceBody; filter: AuditFilter }) {
  const { formatMessage } = useIntl()
  const navigate = useNavigate()
  const { data: people } = useSuspenseQuery(queries.people(workspace.id))
  // Another visit to this page, as with its link or by going back, can bring other days. A change of the filter is no new visit.
  const visit = useRouterState({ select: s => s.resolvedLocation?.state.__TSR_index })
  const set = (part: AuditFilter) => void navigate({ to: '/w/$slug/settings/audit', params: { slug: workspace.slug }, search: { ...filter, ...part }, replace: true })
  return (
    <MarginPart margin={<FormattedMessage id="audit.title" />} as="div">
      <p className="max-w-[40rem] px-2 pt-3 max-medium:px-4">
        <FormattedMessage id="audit.text" values={{ page: words => <a href="/api/docs">{words}</a> }} />
      </p>
      <div className="flex flex-wrap gap-x-4 px-2 *:min-w-[11rem] max-medium:px-4">
        <SelectField label={formatMessage({ id: 'audit.person' })} value={filter.person ?? ''} onChange={e => set({ person: e.target.value || undefined })}>
          <option value="">{formatMessage({ id: 'audit.person.all' })}</option>
          {filter.person && !people.some(p => p.id === filter.person) && <option value={filter.person}>{formatMessage({ id: 'audit.person.other' })}</option>}
          {people
            .toSorted((a, b) => a.name.localeCompare(b.name))
            .map(p => (
              <option key={p.id} value={p.id}>
                {p.name}
              </option>
            ))}
        </SelectField>
        <SelectField label={formatMessage({ id: 'audit.kind' })} value={filter.kind ?? ''} onChange={e => set({ kind: areas.find(a => a === e.target.value) })}>
          <option value="">{formatMessage({ id: 'audit.kind.all' })}</option>
          {areas.map(a => (
            <option key={a} value={a}>
              {formatMessage({ id: `audit.kind.${a}` })}
            </option>
          ))}
        </SelectField>
        <DayField key={`from ${visit}`} label={formatMessage({ id: 'audit.from' })} day={filter.from} onDay={from => set({ from })} />
        <DayField key={`to ${visit}`} label={formatMessage({ id: 'audit.to' })} day={filter.to} onDay={to => set({ to })} />
      </div>
    </MarginPart>
  )
}

/** Keeps what is typed: until the year is whole it is one like 0002, with which the field would be emptied. */
function DayField({ label, day = '', onDay }: { label: string; day?: string; onDay: (day?: string) => void }) {
  const [typed, setTyped] = useState(day)
  const type = (value: string) => {
    setTyped(value)
    if (!value || value >= '1000') onDay(value || undefined)
  }
  return <TextField type="date" max={lastDay} label={label} value={typed} onChange={e => type(e.target.value)} />
}

function Entries({ workspace, filter }: { workspace: string; filter: AuditFilter }) {
  const { data, hasNextPage, fetchNextPage, isFetchingNextPage } = useSuspenseInfiniteQuery(audit(workspace, filter))
  const all = data.pages.flatMap(p => p.items)
  const days = Map.groupBy(all, e => dayOf(e.at))
  if (!all.length) return <MarginPart margin={null} as="div"><Empty text={<FormattedMessage id="audit.none" />} /></MarginPart>
  return (
    <>
      {[...days].map(([day, entries]) => (
        <MarginPart key={day} margin={<Day day={day} />}>
          {entries.map(e => (
            <Entry key={e.seq} entry={e} />
          ))}
        </MarginPart>
      ))}
      {hasNextPage && (
        <MarginPart margin={null} as="div">
          <div className="px-2 max-medium:px-4">
            <Button working={isFetchingNextPage} onClick={() => void fetchNextPage()}>
              <FormattedMessage id="audit.more" />
            </Button>
          </div>
        </MarginPart>
      )}
    </>
  )
}

function Entry({ entry }: { entry: AuditEntry }) {
  const { formatDate, formatTime } = useIntl()
  const { at, kind, via, address, data } = entry
  const date = new Date(at)
  return (
    <li className="max-w-[56rem]" data-logged={kind}>
      <details>
        <summary className="flex min-h-[2.5rem] cursor-pointer list-none items-baseline gap-4 rounded-control px-2 py-2 [transition:background_var(--time-quick)] hover:bg-hover max-medium:rounded-none max-medium:px-4 [&::-webkit-details-marker]:hidden">
          <time dateTime={at} className="min-w-[3.5rem] shrink-0 text-muted tabular-nums">
            {formatTime(date)}
          </time>
          <span className="min-w-0 flex-1 wrap-anywhere">
            {sentencesOf(entry).map((s, i) => (
              <span key={i} className="block">
                <Says sentence={s} entry={entry} />
              </span>
            ))}
            {(via !== 'web' || address) && (
              <span className="block text-small text-muted">
                {via !== 'web' && <FormattedMessage id={`audit.via.${via}`} />}
                {via !== 'web' && address && ' · '}
                {address && <FormattedMessage id="audit.address" values={{ address }} />}
              </span>
            )}
          </span>
        </summary>
        <div className="ps-[5.5rem] pe-2 pb-3 max-medium:px-4">
          <p>{formatDate(date, { dateStyle: 'full', timeStyle: 'long' })}</p>
          <pre className="mt-2 rounded-control bg-hover p-3 text-small whitespace-pre-wrap wrap-anywhere">
            {JSON.stringify({ ...entry, data }, null, 2)}
          </pre>
        </div>
      </details>
    </li>
  )
}
