import { useQuery, useQueryClient } from '@tanstack/react-query'
import { useNavigate, useSearch } from '@tanstack/react-router'
import { useDeferredValue, useEffect, useRef, type FormEvent, type ReactNode } from 'react'
import { FormattedMessage, useIntl } from 'react-intl'
import type { WorkspaceBody } from '../../api/gen/types'
import { Area } from '../../api/Area'
import { queries, type Sought } from '../../api/queries'
import { controlClass } from '../../ui/fields'
import { MarginPart } from '../../ui/small'
import { Hits } from './Hits'

const labelClass = 'grid min-w-0 grid-cols-[minmax(0,1fr)] gap-1 font-[500]'
const categories = ['backlog', 'todo', 'in_progress', 'done', 'cancelled'] as const

/** The words and filters stand in the address, so that a link shows a colleague the same search. */
export function Search({ workspace }: { workspace: WorkspaceBody }) {
  const { formatMessage } = useIntl()
  const navigate = useNavigate()
  const sought = useSearch({ from: '/w/$slug/search' })
  const asked = useDeferredValue(sought) // the old hits stay until the new ones are there
  const { data: projects = [] } = useQuery(queries.projects(workspace.id))
  const { data: archived = [] } = useQuery(queries.projectsPutAway(workspace.id, 'archived'))
  const { data: people = [] } = useQuery(queries.people(workspace.id))
  const set = (change: Sought) => void navigate({ to: '/w/$slug/search', params: { slug: workspace.slug }, search: old => ({ ...old, ...change }), replace: true })

  const choice = (name: 'project' | 'status' | 'person', label: ReactNode, any: string, choices: { id: string; name: string }[]) => (
    <label className={labelClass}>
      {label}
      <select className={controlClass} value={sought[name] ?? ''} onChange={e => set({ [name]: e.target.value || undefined })}>
        <option value="">{any}</option>
        {choices.map(c => (
          <option key={c.id} value={c.id}>
            {c.name}
          </option>
        ))}
        {sought[name] && !choices.some(c => c.id === sought[name]) && <option value={sought[name]}>?</option>}
      </select>
    </label>
  )
  return (
    <>
      <MarginPart margin={null} as="div">
        <div className="grid max-w-[48rem] grid-cols-3 gap-3 px-2 max-medium:grid-cols-1 max-medium:px-4">
          <Words workspace={workspace} sought={sought} onChange={q => set({ q })} />
          {choice('project', <FormattedMessage id="search.project" />, formatMessage({ id: 'search.any_project' }), [...projects, ...archived])}
          {choice(
            'status',
            <FormattedMessage id="filter.field.status_category" />,
            formatMessage({ id: 'search.any_status' }),
            categories.map(id => ({ id, name: formatMessage({ id: `category.${id}` }) })),
          )}
          {choice('person', <FormattedMessage id="filter.field.assignee" />, formatMessage({ id: 'search.any_person' }), people)}
        </div>
      </MarginPart>
      <Area failed={<FormattedMessage id="search.failed" />}>
        {asked.q ? (
          <Hits workspace={workspace} sought={asked} onEverywhere={() => set({ project: undefined, status: undefined, person: undefined })} />
        ) : (
          <MarginPart margin={null} as="div">
            <p className="px-2 text-muted max-medium:px-4">
              <FormattedMessage id="search.begin" />
            </p>
          </MarginPart>
        )}
      </Area>
    </>
  )
}

/** Asks when somebody pauses, and not with every letter. Enter opens the task whose key or number stands there. */
function Words({ workspace, sought, onChange }: { workspace: WorkspaceBody; sought: Sought; onChange: (q?: string) => void }) {
  const client = useQueryClient()
  const navigate = useNavigate()
  const field = useRef<HTMLInputElement>(null)
  const pause = useRef<ReturnType<typeof setTimeout>>(undefined)
  const { q } = sought
  /** What this field has sent. It comes back with the address, later than the next letters. */
  const sent = useRef(new Set([q]))
  useEffect(() => {
    if (sent.current.has(q)) return
    sent.current = new Set([q])
    clearTimeout(pause.current)
    field.current!.value = q ?? ''
  }, [q])
  useEffect(() => () => clearTimeout(pause.current), [])

  const typed = () => field.current?.value.trim() || undefined
  const send = () => {
    clearTimeout(pause.current)
    const now = typed()
    if (now === q) return
    sent.current.add(now)
    onChange(now)
  }
  const openMeant = async (e: FormEvent) => {
    e.preventDefault()
    const now = typed()
    send()
    if (!now) return
    const answer = await client.ensureQueryData(queries.search(workspace.id, { ...sought, q: now })).catch(() => undefined) // the page says why
    if (answer?.meant && typed() === now) void navigate({ to: '/w/$slug/t/$key', params: { slug: workspace.slug, key: answer.meant } })
  }
  return (
    <form role="search" className="col-span-full" onSubmit={e => void openMeant(e)}>
      <label className={labelClass}>
        <FormattedMessage id="search.words" />
        <input
          ref={field}
          type="search"
          name="q"
          maxLength={200}
          autoComplete="off"
          spellCheck={false}
          className={controlClass}
          defaultValue={q}
          onChange={() => {
            clearTimeout(pause.current)
            pause.current = setTimeout(send, 400)
          }}
        />
      </label>
    </form>
  )
}
