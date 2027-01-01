import '../../i18n/projects'
import '../../i18n/search'
import '../../i18n/work'
import { useQuery, useQueryClient, type QueryClient } from '@tanstack/react-query'
import { useNavigate } from '@tanstack/react-router'
import { useEffect, useId, useRef, useState, type KeyboardEvent, type ReactNode } from 'react'
import { FormattedMessage, useIntl } from 'react-intl'
import type { Mark, TaskBody, TaskItem, WorkspaceBody } from '../../api/gen/types'
import type { Tasks } from '../../api/live/lists'
import { queries } from '../../api/queries'
import { Reason } from '../../api/Reason'
import { isGone } from '../../api/request'
import { chooseAppearance } from '../../ui/Appearance'
import { Dialog } from '../../ui/Dialog'
import { controlClass, Wrong } from '../../ui/fields'
import { Icon } from '../../ui/Icon'
import { isComposing } from '../../ui/isComposing'
import { itemClass } from '../../ui/menuLooks'
import { Marked } from '../search'
import { settingsFor, type SettingsPage } from '../workspaces'
import { lastProject } from './lastProject'
import { open as openDialog, type Opened } from './opened'

type Props = { workspace: WorkspaceBody; /** Key of the project that is open. */ projectKey?: string; open: boolean; onClose: () => void }
type Entry = { id: string; group: 'tasks' | 'projects' | 'people' | 'commands' | 'found'; icon: string; name: string; marks?: Mark[]; hint?: string; run: () => void }

/** One field for everything: a task by its key or its words, a project, what somebody works on, and what one can do. */
export const Commands = ({ open, onClose, ...rest }: Props) => (
  <Dialog title={<FormattedMessage id="commands.title" />} open={open} onClose={onClose} returnTo={() => document.querySelector('main')} wide>
    <Search onClose={onClose} {...rest} />
  </Dialog>
)

const isKey = /^[a-z][a-z0-9]*-\d+$/i
// What the server finds comes last, so that nothing moves away under the hand when it arrives.
const mostOf = { tasks: 8, projects: 6, people: 4, commands: 20, found: 9 }

function Search({ workspace, projectKey, onClose }: Omit<Props, 'open'>) {
  const { formatMessage } = useIntl()
  const client = useQueryClient()
  const id = useId()
  const field = useRef<HTMLInputElement>(null)
  const [text, setText] = useState('')
  const [at, setAt] = useState(0)
  const [fault, setFault] = useState<ReactNode>()
  const all = useEntries(workspace, projectKey)
  const { toTask } = useWays(workspace)
  const words = text.toLocaleLowerCase().split(/\s+/).filter(Boolean)
  const found = words.length ? all.filter(e => words.every(w => `${e.group === 'commands' ? e.id : ''} ${e.name} ${e.hint ?? ''}`.toLocaleLowerCase().includes(w))) : all.filter(e => e.group === 'commands' || e.group === 'projects')
  const { hits, isSearching, failed } = useHits(workspace, text.trim(), new Set(found.filter(e => e.group === 'tasks').slice(0, mostOf.tasks).map(e => e.id)))
  const groups = Object.entries(mostOf).map(([group, most]) => [group as Entry['group'], [...found, ...hits].filter(e => e.group === group).slice(0, most)] as const)
  const shown = groups.flatMap(([, entries]) => entries)
  const chosen = Math.min(at, shown.length - 1)

  const run = (entry?: Entry) => {
    if (!entry) return
    onClose()
    entry.run()
  }
  /** A whole key opens its task, also one that no page has loaded. */
  const openKey = async (key: string) => {
    try {
      await client.fetchQuery(queries.taskByKey(workspace.id, key))
      if (!field.current) return // closed meanwhile
      onClose()
      toTask(key)
    } catch (e) {
      setFault(isGone(e) ? <FormattedMessage id="commands.no_task" values={{ key }} /> : <Reason fault={e} />)
    }
  }
  const onKeyDown = (e: KeyboardEvent) => {
    if (isComposing(e)) return
    const step = { ArrowDown: 1, ArrowUp: -1 }[e.key]
    if (step) setAt((chosen + step + shown.length) % (shown.length || 1))
    else if (e.key === 'Enter' && isKey.test(text.trim())) void openKey(text.trim().toUpperCase())
    else if (e.key === 'Enter') run(shown[chosen])
    else return
    e.preventDefault()
  }
  return (
    <div className="grid grid-cols-[minmax(0,1fr)] gap-2 px-2 pt-3">
      <input
        ref={field}
        type="search"
        role="combobox"
        // eslint-disable-next-line jsx-a11y/no-autofocus -- somebody asked for exactly this field
        autoFocus
        autoComplete="off"
        spellCheck={false}
        className={controlClass}
        aria-label={formatMessage({ id: 'commands.title' })}
        placeholder={formatMessage({ id: 'commands.placeholder' })}
        aria-expanded={shown.length > 0}
        aria-controls={shown.length ? `${id}-all` : undefined}
        aria-activedescendant={chosen >= 0 ? `${id}-${chosen}` : undefined}
        value={text}
        onChange={e => {
          setText(e.target.value)
          setAt(0)
          setFault(undefined)
        }}
        onKeyDown={onKeyDown}
      />
      <div role="alert" className="*:p-0">
        {fault && <Wrong>{fault}</Wrong>}
      </div>
      {shown.length > 0 && (
        <div id={`${id}-all`} role="listbox" aria-label={formatMessage({ id: 'commands.title' })} className="max-h-[min(24rem,55dvh)] overflow-auto">
          {groups.map(
            ([group, entries]) =>
              entries.length > 0 && (
                <div key={group} role="group" aria-labelledby={`${id}-${group}`}>
                  <div id={`${id}-${group}`} className="px-2 pt-3 pb-1 text-small text-muted">
                    <FormattedMessage id={`commands.${group}`} />
                  </div>
                  {entries.map(entry => {
                    const place = shown.indexOf(entry)
                    return (
                      // eslint-disable-next-line jsx-a11y/click-events-have-key-events -- the keys come from the field
                      <div
                        key={entry.id}
                        ref={place === chosen ? intoView : undefined}
                        id={`${id}-${place}`}
                        role="option"
                        tabIndex={-1}
                        aria-selected={place === chosen}
                        className={`${itemClass} aria-selected:bg-selected aria-selected:outline-2 aria-selected:outline-focus`}
                        onPointerDown={e => e.preventDefault()}
                        onClick={() => run(entry)}
                      >
                        <Icon name={entry.icon} className="shrink-0 text-[1.125rem] text-muted" />
                        <span className="min-w-1/3 flex-1 truncate" title={entry.name}>
                          <Marked text={entry.name} marks={entry.marks ?? []} />
                        </span>
                        {entry.hint && <span className="min-w-0 truncate text-small text-muted tabular-nums font-stretch-92%" title={entry.hint}>
                            {entry.hint}
                          </span>}
                      </div>
                    )
                  })}
                </div>
              ),
          )}
        </div>
      )}
      <p role="status" className="px-2 pb-2 text-muted empty:hidden">
        {isKey.test(text.trim()) && !shown.length ? (
          <FormattedMessage id="commands.key" />
        ) : isSearching ? (
          <FormattedMessage id="commands.searching" />
        ) : failed ? (
          <Reason fault={failed} />
        ) : (
          !shown.length && <FormattedMessage id="commands.nothing" />
        )}
      </p>
    </div>
  )
}

const intoView = (option: HTMLElement | null) => option?.scrollIntoView({ block: 'nearest' })

/** What the server finds in all tasks, asked when somebody pauses. Only the answer to what stands in the field counts. */
function useHits(workspace: WorkspaceBody, text: string, shown: Set<string>) {
  const { formatMessage } = useIntl()
  const navigate = useNavigate()
  const { toTask } = useWays(workspace)
  const [asked, setAsked] = useState('')
  useEffect(() => {
    const pause = setTimeout(() => setAsked(text), 300)
    return () => clearTimeout(pause)
  }, [text])
  const isAsked = !!text && asked === text
  const { data, error } = useQuery({ ...queries.search(workspace.id, { q: asked }), enabled: isAsked })
  const items = isAsked ? (data?.items ?? []) : []
  const hits: Entry[] = items
    .filter(t => !shown.has(t.key))
    .slice(0, mostOf.found - 1)
    .map(t => ({ id: `found-${t.key}`, group: 'found', icon: 'check-square', name: t.title, marks: t.title_marks, hint: t.key, run: () => toTask(t.key) }))
  if (items.length)
    hits.push({
      id: 'found',
      group: 'found',
      icon: 'magnifying-glass',
      name: formatMessage({ id: 'commands.all_hits' }, { words: text }),
      run: () => void navigate({ to: '/w/$slug/search', params: { slug: workspace.slug }, search: { q: text } }),
    })
  return { hits, isSearching: !!text && !(isAsked && (data ?? error)), failed: isAsked && !data ? error : null }
}

function useWays({ slug }: WorkspaceBody) {
  const navigate = useNavigate()
  return {
    to: (to: '/w/$slug' | '/w/$slug/inbox' | '/w/$slug/search' | '/w/$slug/projects' | `/w/$slug/settings/${'people' | SettingsPage}`) => void navigate({ to, params: { slug } }),
    toTask: (key: string) => void navigate({ to: '/w/$slug/t/$key', params: { slug, key } }),
    toProject: (key: string) => void navigate({ to: '/w/$slug/p/$key', params: { slug, key } }),
    /** The tasks of somebody in this project. */
    toPerson: (key: string, person: string) => void navigate({ to: '/w/$slug/p/$key', params: { slug, key }, search: { layout: 'list', filter: [{ field: 'assignee', op: 'in', values: [person] }] } }),
    toAccount: () => void navigate({ to: '/account/profile' }),
  }
}

function useEntries(workspace: WorkspaceBody, projectKey?: string): Entry[] {
  const { formatMessage } = useIntl()
  const client = useQueryClient()
  const [tasks] = useState(() => loadedTasks(client, workspace.id))
  const { data: projects = [] } = useQuery(queries.projects(workspace.id))
  const { data: people = [] } = useQuery(queries.people(workspace.id))
  const ways = useWays(workspace)
  const { permissions } = workspace
  const settings = settingsFor(workspace)[0]
  const here = projects.find(p => p.key === projectKey) ?? projects.find(p => p.id === lastProject(workspace.id)) ?? projects[0]
  const nameOf = new Map(projects.map(p => [p.id, p.name]))

  const command = (id: string, icon: string, name: string, run: () => void, hint?: string): Entry => ({ id, group: 'commands', icon, name, run, hint })
  const dialog = (name: Opened) => () => openDialog(name)
  return [
    ...tasks.map(t => ({ id: t.key, group: 'tasks' as const, icon: 'check-square', name: t.title, hint: `${t.key} · ${nameOf.get(t.project_id) ?? ''}`, run: () => ways.toTask(t.key) })),
    ...projects.map(p => ({ id: p.id, group: 'projects' as const, icon: 'folder-simple', name: p.name, hint: p.key, run: () => ways.toProject(p.key) })),
    ...(here
      ? people.filter(p => p.active).map(p => ({ id: p.id, group: 'people' as const, icon: 'user', name: p.name, hint: formatMessage({ id: 'commands.person' }, { project: here.name }), run: () => ways.toPerson(here.key, p.id) }))
      : []),
    command('new-task', 'plus', formatMessage({ id: 'task.new' }), dialog('task'), 'C'),
    ...(permissions.includes('projects.create') ? [command('new-project', 'plus', formatMessage({ id: 'project.new' }), dialog('project'))] : []),
    command('work', 'check-square', formatMessage({ id: 'navigation.work' }), () => ways.to('/w/$slug')),
    command('inbox', 'tray', formatMessage({ id: 'navigation.inbox' }), () => ways.to('/w/$slug/inbox')),
    command('search', 'magnifying-glass', formatMessage({ id: 'commands.search_page' }), () => ways.to('/w/$slug/search')),
    command('projects', 'folder-simple', formatMessage({ id: 'projects.all' }), () => ways.to('/w/$slug/projects')),
    ...(permissions.includes('members.read') ? [command('people', 'users-three', formatMessage({ id: 'people.title' }), () => ways.to('/w/$slug/settings/people'))] : []),
    ...(settings ? [command('settings', 'gear', formatMessage({ id: 'workspace.settings' }), () => ways.to(`/w/$slug/settings/${settings}`))] : []),
    command('account', 'user', formatMessage({ id: 'account.profile' }), ways.toAccount),
    ...(['system', 'light', 'dark'] as const).map(a => command(`appearance-${a}`, { system: 'desktop', light: 'sun', dark: 'moon' }[a], formatMessage({ id: `commands.appearance.${a}` }), () => chooseAppearance(a))),
    command('keys', 'list-checks', formatMessage({ id: 'keys.title' }), dialog('keys'), '?'),
  ]
}

/** What the pages have loaded, the newest first. They are there at once, before the server has answered. */
function loadedTasks(client: QueryClient, workspace: string) {
  const all = new Map<string, TaskItem>()
  const note = (t: TaskItem) => !t.deleted_at && (all.get(t.id)?.version ?? 0) <= t.version && all.set(t.id, t)
  for (const [, data] of client.getQueriesData<Tasks>({ queryKey: ['workspace', workspace, 'tasks'] })) data?.sections.forEach(s => s.items.forEach(note))
  for (const [key, data] of client.getQueriesData<TaskBody>({ queryKey: ['workspace', workspace, 'task'] })) if (key.length === 4 && data) note(data)
  return [...all.values()].toSorted((a, b) => (a.updated_at < b.updated_at ? 1 : -1))
}
