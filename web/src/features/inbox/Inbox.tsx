import { useQuery, useSuspenseInfiniteQuery, useSuspenseQueries } from '@tanstack/react-query'
import { Link, useSearch } from '@tanstack/react-router'
import { useState } from 'react'
import { FormattedMessage, useIntl } from 'react-intl'
import type { Notification, WorkspaceBody } from '../../api/gen/types'
import { queries } from '../../api/queries'
import { Button } from '../../ui/Button'
import { Empty } from '../../ui/Empty'
import { Day, Moment } from '../../ui/Moment'
import { Face, MarginPart } from '../../ui/small'
import { Due, statusOf, toDay, useToday, useWords, type Words } from '../tasks'
import { useRead } from './useRead'

type Told = Notification & { isUnread: boolean }

/** What somebody was told, by task, the newest first. */
export function Inbox({ workspace, isAll }: { workspace: WorkspaceBody; isAll: boolean }) {
  const { formatTime } = useIntl()
  const { data, hasNextPage, fetchNextPage, isFetchingNextPage } = useSuspenseInfiniteQuery(queries.inbox(workspace.id, isAll))
  const { task: open } = useSearch({ from: '/w/$slug/inbox' })
  const told = useTold(data.pages.flatMap(p => p.items), isAll ? undefined : open)
  const words = useWords(workspace.id)
  const today = useToday() // The time in the margin becomes "Yesterday" at midnight.

  const groups = [...Map.groupBy(told, n => n.task?.id ?? n.id).values()]
  const parts: { name: string; groups: Told[][] }[] = []
  for (const group of groups) {
    const at = new Date(group[0]!.created_at)
    const name = toDay(at) === today ? formatTime(at) : toDay(at)
    if (parts.at(-1)?.name === name) parts.at(-1)!.groups.push(group)
    else parts.push({ name, groups: [group] })
  }
  if (!parts.length)
    return (
      <MarginPart margin={null} as="div">
        <Empty text={<FormattedMessage id={isAll ? 'inbox.empty.all' : 'inbox.empty'} />} />
      </MarginPart>
    )
  return (
    <>
      {parts.map(({ name, groups }) => (
        <MarginPart key={groups[0]![0]!.id} margin={/^\d{4}-/.test(name) ? <Day day={name} /> : name}>
          {groups.map(group => (
            <Group key={group[0]!.task?.id ?? group[0]!.id} {...{ workspace, words, group }} isOpen={!!open && group[0]!.task?.key === open} />
          ))}
        </MarginPart>
      ))}
      {hasNextPage && (
        <MarginPart margin={null} as="div">
          <div className="px-2 max-medium:px-4">
            <Button working={isFetchingNextPage} onClick={() => void fetchNextPage()}>
              <FormattedMessage id="work.more" />
            </Button>
          </div>
        </MarginPart>
      )}
    </>
  )
}

/** Among the unread, what is about the open task stays in its place after it was read, so that nothing jumps under the hand. */
function useTold(items: Notification[], open: string | undefined): Told[] {
  const [kept, setKept] = useState<ReadonlyMap<string, Notification>>(new Map())
  const more = items.filter(n => open && n.task?.key === open && !kept.has(n.id))
  if (more.length) setKept(new Map([...kept, ...more.map(n => [n.id, n] as const)]))
  const here = new Set(items.map(n => n.id))
  return [...items.map(n => ({ ...n, isUnread: !n.read_at })), ...[...kept.values()].filter(n => !here.has(n.id)).map(n => ({ ...n, isUnread: false }))].sort((a, b) => (a.id < b.id ? 1 : -1))
}

const rowClass = 'rounded-control px-2 py-[0.625rem] hover:bg-hover aria-[current]:bg-selected max-medium:rounded-none max-medium:px-4'
const linkClass = 'text-inherit no-underline wrap-anywhere hover:underline'

/** A task, and below it what happened to it. What is about no single task stands alone. */
function Group({ workspace, words, group, isOpen }: { workspace: WorkspaceBody; words: Words; group: Told[]; isOpen: boolean }) {
  const { task } = group[0]!
  const lines = group.map((n, at) => <Line key={n.id} {...{ workspace, words, told: n }} isDated={at > 0} />)
  if (!task) return <li className={rowClass}>{lines}</li>
  return (
    <li className={rowClass} data-task-row={task.key} data-id={task.id} aria-current={isOpen || undefined}>
      <Link to="." search={old => ({ ...old, task: task.key })} data-open={task.key} className={`${linkClass} ${group.some(n => n.isUnread) ? 'font-[620]' : ''}`}>
        <span className="font-[400] text-muted tabular-nums font-stretch-92%">{task.key}</span> {task.title}
      </Link>
      {lines}
    </li>
  )
}

function Line({ workspace, words, told, isDated }: { workspace: WorkspaceBody; words: Words; told: Told; isDated: boolean }) {
  const { formatMessage } = useIntl()
  const { kind, quote, isUnread, created_at } = told
  const person = words.people.get(told.actor_id ?? '')
  const who = person?.name ?? formatMessage({ id: 'inbox.somebody' })
  const isReminder = kind === 'due_soon' || kind === 'overdue'
  return (
    <div className="mt-1 flex items-start gap-2" data-told={kind} data-unread={isUnread || undefined}>
      {!isReminder && <Face name={who} picture={person?.picture} />}
      <div className="min-w-0 flex-1 pt-[0.125rem]">
        <p className={`wrap-anywhere ${isUnread ? 'font-[580]' : 'text-muted'}`}>
          {isUnread && (
            <span className="sr-only">
              <FormattedMessage id="inbox.unread" />{' '}
            </span>
          )}
          <What {...{ workspace, told, who }} />
          {isDated && (
            <span className="text-small font-[400] text-muted">
              {' · '}
              <Moment at={created_at} />
            </span>
          )}
        </p>
        {quote && <p className="line-clamp-2 max-w-(--reading-width) wrap-anywhere text-muted">“{quote}”</p>}
      </div>
    </div>
  )
}

function What({ workspace, told, who }: { workspace: WorkspaceBody; told: Told; who: string }) {
  const { kind, task, tasks } = told
  if (kind === 'added_to_project') return <Added {...{ workspace, told, who }} />
  if (!task) return <Given {...{ workspace, told, who }} />
  if (kind === 'status_changed') return <NewStatus workspace={workspace.id} project={task.project_id} status={task.status_id} who={who} />
  if (kind === 'due_soon' || kind === 'overdue')
    return (
      <>
        <FormattedMessage id={`inbox.${kind}`} /> <Due day={task.due_date} isDone={!!task.completed_at} />
      </>
    )
  return <FormattedMessage id={`inbox.${kind}`} values={{ who, count: tasks }} />
}

/** What the status is now, because it may have changed again since. */
function NewStatus({ workspace, project, status, who }: { workspace: string; project: string; status: string; who: string }) {
  const [{ data }] = useSuspenseQueries({ queries: [queries.project(workspace, project)] })
  return <FormattedMessage id="inbox.status_changed" values={{ who, status: statusOf(data, status).name }} />
}

/** Many tasks at once stand on the page "My work". */
function Given({ workspace: { id, slug }, told, who }: { workspace: WorkspaceBody; told: Told; who: string }) {
  const read = useRead(id)
  return (
    <Link to="/w/$slug" params={{ slug }} className={linkClass} onClick={() => read.mutate({ ids: [told.id] })}>
      <FormattedMessage id="inbox.assigned" values={{ who, count: told.tasks }} />
    </Link>
  )
}

function Added({ workspace: { id, slug }, told, who }: { workspace: WorkspaceBody; told: Told; who: string }) {
  const read = useRead(id)
  // Archived ones are not among them. What is about a project that the person has lost, the server does not send.
  const { data } = useQuery(queries.projects(id))
  const project = data?.find(p => p.id === told.project_id)
  if (!project) return <FormattedMessage id="inbox.added" values={{ who }} />
  return (
    <Link to="/w/$slug/p/$key" params={{ slug, key: project.key }} className={linkClass} onClick={() => read.mutate({ ids: [told.id] })}>
      <FormattedMessage id="inbox.added_to_project" values={{ who, project: project.name }} />
    </Link>
  )
}
