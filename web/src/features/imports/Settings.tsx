import { useSuspenseQueries, useSuspenseQuery } from '@tanstack/react-query'
import { useId, useState, type ReactNode } from 'react'
import { FormattedMessage, useIntl } from 'react-intl'
import { Area } from '../../api/Area'
import type { ImportAnswerBody, IntoProject, IntoStatus } from '../../api/gen/types'
import { queries } from '../../api/queries'
import { controlClass, SelectField, TextField } from '../../ui/fields'
import { priorities } from '../../ui/Priority'
import { formClass, MarginPart } from '../../ui/small'
import { useSettle } from './useSettle'

type Props = { workspace: string; data: ImportAnswerBody }
const charsets = ['utf-8', 'utf-16le', 'utf-16be', 'windows-1252', 'windows-1250', 'windows-1251', 'windows-1254'] as const
const separators = ['comma', 'semicolon', 'tab', 'pipe'] as const
const categories = ['backlog', 'todo', 'in_progress', 'done', 'cancelled'] as const
const orders = ['ymd', 'dmy', 'mdy'] as const
const targets = ['title', 'description', 'status', 'assignee', 'priority', 'due', 'start', 'labels', 'type', 'parent', 'id', 'author', 'created', 'completed'] as const

/** How the file is written, which the server has guessed, with the first ten lines, where a wrong guess shows. */
export function FormatPart({ workspace, data: { id, options, found } }: Props) {
  const { formatMessage } = useIntl()
  const settle = useSettle(workspace, id)
  const change = (part: Partial<typeof options>) => settle(now => ({ options: { ...now.options, ...part } }))
  const columns = found.columns ?? []
  return (
    <MarginPart margin={<FormattedMessage id="import.format" />} as="div">
      <div className={formClass}>
        <SelectField
          label={formatMessage({ id: 'import.separator' })}
          value={options.separator}
          // Other columns stand there then, so what they are is guessed anew.
          onChange={e => change({ separator: e.target.value as (typeof separators)[number], columns: [] })}
        >
          {separators.map(s => (
            <option key={s} value={s}>
              {formatMessage({ id: `import.separator.${s}` })}
            </option>
          ))}
        </SelectField>
        <SelectField label={formatMessage({ id: 'import.charset' })} help={formatMessage({ id: 'import.charset.help' })} value={options.charset} onChange={e => change({ charset: e.target.value as (typeof charsets)[number] })}>
          {charsets.map(c => (
            <option key={c} value={c}>
              {formatMessage({ id: `import.charset.${c}` })}
            </option>
          ))}
        </SelectField>
        <SelectField
          label={formatMessage({ id: 'import.dates' })}
          help={found.dates_unsure && formatMessage({ id: 'import.dates.unsure' })}
          value={options.dates}
          onChange={e => change({ dates: e.target.value as (typeof orders)[number] })}
        >
          {orders.map(o => (
            <option key={o} value={o}>
              {formatMessage({ id: `import.dates.${o}` })}
            </option>
          ))}
        </SelectField>
      </div>
      {/* eslint-disable-next-line jsx-a11y/no-noninteractive-tabindex -- it scrolls, also with the keyboard */}
      <div className="overflow-x-auto px-2 pb-3 max-medium:px-4" role="group" aria-label={formatMessage({ id: 'import.rows' })} tabIndex={0}>
        <table className="border-collapse text-small" data-first-rows>
          <caption className="pb-1 text-start text-muted">
            <FormattedMessage id="import.rows" />
          </caption>
          <thead>
            <tr>
              {columns.map((name, at) => (
                <th key={at} scope="col" className="max-w-[14rem] truncate border-be border-line py-1 pe-4 text-start font-[600]" title={name}>
                  {name}
                </th>
              ))}
            </tr>
          </thead>
          <tbody>
            {(found.rows ?? []).map((row, line) => (
              <tr key={line}>
                {columns.map((_, at) => (
                  <td key={at} className="max-w-[14rem] truncate border-be border-line py-1 pe-4" title={row[at]}>
                    {row[at]}
                  </td>
                ))}
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    </MarginPart>
  )
}

/** Something of the file on the left, and on the right what becomes of it. */
export function Into({ name, note, value, onChange, children }: { name: ReactNode; note?: string; value: string; onChange: (value: string) => void; children: ReactNode }) {
  const id = useId()
  return (
    <li className="grid max-w-[48rem] grid-cols-[minmax(0,1fr)_minmax(0,1fr)] items-center gap-x-4 gap-y-1 px-2 py-1 max-medium:grid-cols-[minmax(0,1fr)] max-medium:px-4 max-medium:py-2" data-person-row>
      <div className="grid">
        <label htmlFor={id} className="wrap-anywhere">
          {name}
        </label>
        {note && (
          <span className="truncate text-small text-muted" id={`${id}-note`}>
            {note}
          </span>
        )}
      </div>
      <select id={id} aria-describedby={note && `${id}-note`} className={`${controlClass} w-full`} value={value} onChange={e => onChange(e.target.value)}>
        {children}
      </select>
    </li>
  )
}

export function Columns({ workspace, data: { id, options, found } }: Props) {
  const { formatMessage } = useIntl()
  const settle = useSettle(workspace, id)
  const { data: fields } = useSuspenseQuery(queries.fields(workspace))
  const change = (at: number, to: string) =>
    settle(now => {
      // Only one column can be the title. An extra field of its own can be made for as many as there are.
      const columns = (found.columns ?? []).map((_, i) => {
        const is = now.options.columns?.[i] ?? ''
        return i === at ? to : is === to && to !== 'new' ? '' : is
      })
      return { options: { ...now.options, columns } }
    })
  return (
    <MarginPart margin={<FormattedMessage id="import.columns" />}>
      {(found.columns ?? []).map((name, at) => (
        <Into
          key={at}
          name={name || <FormattedMessage id="import.column.nameless" values={{ number: at + 1 }} />}
          note={found.rows?.map(r => r[at]).find(Boolean)}
          value={options.columns?.[at] ?? ''}
          onChange={to => change(at, to)}
        >
          <option value="">{formatMessage({ id: 'import.column.none' })}</option>
          {targets.map(t => (
            <option key={t} value={t}>
              {formatMessage({ id: `import.column.${t}` })}
            </option>
          ))}
          <option value="new">{formatMessage({ id: 'import.column.new' })}</option>
          {fields
            .filter(f => !f.archived_at)
            .map(f => (
              <option key={f.id} value={`field:${f.id}`}>
                {f.name}
              </option>
            ))}
        </Into>
      ))}
    </MarginPart>
  )
}

/** Where the tasks go. `from` is the project in Jira or in an export; a table has none. */
export function ProjectPart({ workspace, data: { id, mapping, found }, from = '' }: Props & { from?: string }) {
  const { formatMessage } = useIntl()
  const settle = useSettle(workspace, id)
  const { data: projects } = useSuspenseQuery(queries.projects(workspace))
  const project: IntoProject = mapping.projects?.find(p => p.from === from) ?? { from }
  const isPrivate = found.projects?.find(p => p.key === from)?.private
  const places = projects.filter(p => /manager|contributor/.test(p.role) && !p.archived_at && !p.deleted_at)
  const change = (part: Partial<IntoProject>) => settle(now => ({ mapping: { ...now.mapping, projects: [...(now.mapping.projects ?? []).filter(p => p.from !== from), { ...project, ...part }] } }))
  return (
    <MarginPart margin={<FormattedMessage id={from ? 'import.project.from' : 'import.project'} values={{ key: from }} />} as="div">
      <div className={formClass}>
        <SelectField label={formatMessage({ id: 'import.project.into' })} help={!project.id && formatMessage({ id: isPrivate ? 'import.project.private' : 'import.project.seen' })} value={project.id ?? ''} onChange={e => change({ id: e.target.value || null })}>
          <option value="">{formatMessage({ id: 'import.project.new' })}</option>
          {places.map(p => (
            <option key={p.id} value={p.id}>
              {p.name}
            </option>
          ))}
        </SelectField>
        {!project.id && (
          <>
            <Typed label={formatMessage({ id: 'import.project.name' })} value={project.name ?? ''} maxLength={120} onDone={name => change({ name })} />
            <Typed
              label={formatMessage({ id: 'import.project.key' })}
              help={formatMessage({ id: 'import.project.key.help' })}
              value={project.key ?? ''}
              maxLength={10}
              onDone={key => change({ key: key.toUpperCase() })}
            />
          </>
        )}
      </div>
    </MarginPart>
  )
}

/** A text that is sent when somebody leaves the field or presses Enter. */
function Typed({ value, onDone, ...rest }: { label: string; help?: string; value: string; maxLength: number; onDone: (value: string) => void }) {
  const [typed, setTyped] = useState<string>()
  const done = () => {
    const now = typed?.trim()
    setTyped(undefined)
    if (now && now !== value) onDone(now)
  }
  return (
    <TextField {...rest} autoComplete="off" spellCheck={false} value={typed ?? value} onChange={e => setTyped(e.target.value)} onBlur={done} onKeyDown={e => e.key === 'Enter' && !e.nativeEvent.isComposing && done()} />
  )
}

export function IntoStatuses({ from = '', ...props }: Props & { from?: string }) {
  const into = props.data.mapping.projects?.find(p => p.from === from)?.id
  return (
    <MarginPart margin={<FormattedMessage id={from ? 'import.statuses.from' : 'import.statuses'} values={{ key: from }} />} as="div">
      <Area failed={<FormattedMessage id="import.statuses" />}>{into ? <StatusesThere {...props} from={from} project={into} /> : <Statuses {...props} from={from} />}</Area>
    </MarginPart>
  )
}

function StatusesThere({ project, ...props }: Props & { from: string; project: string }) {
  const { data } = useSuspenseQuery(queries.project(props.workspace, project))
  return <Statuses {...props} there={data.statuses} />
}

/** In a project that is there, one of its statuses. A new one gets them all, and only what they mean is asked. */
function Statuses({ workspace, data: { id, mapping }, from: project, there }: Props & { from: string; there?: { id: string; name: string }[] }) {
  const { formatMessage } = useIntl()
  const settle = useSettle(workspace, id)
  const change = (from: string, part: Partial<IntoStatus>) =>
    settle(now => ({ mapping: { ...now.mapping, statuses: now.mapping.statuses?.map(s => (s.from === from && s.project === project ? { ...s, ...part } : s)) } }))
  const entries = (mapping.statuses ?? []).filter(s => s.project === project).map(({ from, to, category }) => (
    <Into key={from} name={from} value={(there ? to : category) ?? ''} onChange={value => change(from, there ? { to: value } : { category: value as IntoStatus['category'] })}>
      {there
        ? there.map(s => (
            <option key={s.id} value={s.id}>
              {s.name}
            </option>
          ))
        : categories.map(c => (
            <option key={c} value={c}>
              {formatMessage({ id: `category.${c}` })}
            </option>
          ))}
    </Into>
  ))
  return <ul>{entries}</ul>
}

export function IntoPeople({ workspace, data: { id, mapping, source } }: Props) {
  const { formatMessage } = useIntl()
  const settle = useSettle(workspace, id)
  const [{ data: people }] = useSuspenseQueries({ queries: [queries.people(workspace)] })
  if (!mapping.people?.length) return null
  return (
    <MarginPart margin={<FormattedMessage id="import.people" />}>
      {mapping.people.map(({ from, name, user_id }) => (
        <Into
          key={from}
          name={source === 'taskpro' ? name : from} // there they are ids
          note={source === 'taskpro' ? undefined : name}
          value={user_id ?? ''}
          onChange={to => settle(now => ({ mapping: { ...now.mapping, people: now.mapping.people?.map(p => (p.from === from ? { ...p, user_id: to || null } : p)) } }))}
        >
          <option value="">{formatMessage({ id: 'import.people.nobody' })}</option>
          {people
            .filter(p => p.active)
            .map(p => (
              <option key={p.id} value={p.id}>
                {p.name}
              </option>
            ))}
        </Into>
      ))}
    </MarginPart>
  )
}

export function IntoPriorities({ workspace, data: { id, mapping } }: Props) {
  const { formatMessage } = useIntl()
  const settle = useSettle(workspace, id)
  if (!mapping.priorities?.length) return null
  return (
    <MarginPart margin={<FormattedMessage id="import.priorities" />}>
      {mapping.priorities.map(({ from, to }) => (
        <Into key={from} name={from} value={String(to)} onChange={value => settle(now => ({ mapping: { ...now.mapping, priorities: now.mapping.priorities?.map(p => (p.from === from ? { from, to: Number(value) } : p)) } }))}>
          {priorities.map((name, at) => (
            <option key={name} value={at}>
              {formatMessage({ id: `priority.${name}` })}
            </option>
          ))}
        </Into>
      ))}
    </MarginPart>
  )
}
