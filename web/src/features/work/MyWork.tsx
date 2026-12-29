import { useQueryClient, useSuspenseQueries, useSuspenseQuery } from '@tanstack/react-query'
import { Link, useSearch } from '@tanstack/react-router'
import { useEffect, useLayoutEffect, useMemo, useRef, useState, type FocusEvent } from 'react'
import { FormattedMessage } from 'react-intl'
import type { TaskItem, WorkspaceBody } from '../../api/gen/types'
import { liveOf } from '../../api/live/live'
import { queries } from '../../api/queries'
import { Reason } from '../../api/Reason'
import { useChange } from '../../api/useChange'
import { Button, buttonLooks } from '../../ui/Button'
import { Empty } from '../../ui/Empty'
import { complain } from '../../ui/messages'
import { MarginPart } from '../../ui/small'
import { addDays, useToday, useWords } from '../tasks'
import { askMyWork } from './asked'
import { byDay } from './days'
import { GroupName } from './GroupName'
import { Row } from './Row'

/** As long as "Undo" stands there. */
const shownWhenFinished = 10_000

/** What is assigned to somebody and not done, from every project, by the day on which it is due. */
export function MyWork({ workspace }: { workspace: WorkspaceBody }) {
  const { data } = useSuspenseQuery(queries.tasks(workspace.id, askMyWork))
  const { items, next } = data.sections[0]!
  const [finished, setFinished] = useFinished()
  const day = useToday()
  const groups = useMemo(() => byDay([...items, ...finished.filter(f => !items.some(t => t.id === f.id))], day, addDays(day, 7)), [items, finished, day])
  const ids = [...new Set(groups.flatMap(g => g.tasks.map(t => t.project_id)))]
  const projects = new Map(useSuspenseQueries({ queries: ids.map(id => queries.project(workspace.id, id)) }).map(({ data }) => [data.id, data]))
  const words = useWords(workspace.id)
  const open = useSearch({ from: '/w/$slug/' }).task
  const focus = useRowFocus()

  if (!groups.length)
    return (
      <MarginPart margin={null} as="div">
        <Empty text={<FormattedMessage id="work.empty" />}>
          <Link to="/w/$slug/projects" params={{ slug: workspace.slug }} className={buttonLooks.normal}>
            <FormattedMessage id="work.projects" />
          </Link>
        </Empty>
      </MarginPart>
    )
  return (
    <div {...focus}>
      {groups.map(({ name, tasks }) => (
        <MarginPart key={name} margin={<GroupName name={name} today={day} />}>
          {tasks.map(t => (
            <Row
              key={t.id}
              {...{ workspace, words, task: t, onFinished: setFinished }}
              project={projects.get(t.project_id)!}
              isOpen={open === t.key}
              isDated={name === 'overdue' || name === 'later'}
            />
          ))}
        </MarginPart>
      ))}
      {next && (
        <MarginPart margin={null} as="div">
          <More workspace={workspace.id} />
        </MarginPart>
      )}
    </div>
  )
}

/** What somebody has just finished here stays in its place for a while, so that nothing jumps and a slip can be seen. */
function useFinished() {
  const [finished, setFinished] = useState<(TaskItem & { until: number })[]>([])
  useEffect(() => {
    if (!finished.length) return
    const timer = setTimeout(() => setFinished(all => all.filter(f => f.until > Date.now())), Math.min(...finished.map(f => f.until)) - Date.now() + 10)
    return () => clearTimeout(timer)
  }, [finished])
  const note = (task: TaskItem, isDone: boolean) =>
    setFinished(all => [...all.filter(f => f.id !== task.id), ...(isDone ? [{ ...task, until: Date.now() + shownWhenFinished }] : [])])
  return [finished, note] as const
}

/** A row can move to another day or go away while one of its buttons has the focus. Then that button gets it back, or the row that follows. */
function useRowFocus() {
  const last = useRef<{ key: string; at: number; name: string }>(undefined)
  const rows = () => [...document.querySelectorAll<HTMLElement>('[data-task-row]')]
  useLayoutEffect(() => {
    if (!last.current || document.activeElement !== document.body) return
    const { key, at, name } = last.current
    const all = rows()
    const row = all.find(r => r.dataset.taskRow === key) ?? all[Math.min(at, all.length - 1)]
    const button = row?.querySelector<HTMLElement>(`[data-in-row="${name}"]`) ?? row?.querySelector<HTMLElement>('a')
    button?.focus({ preventScroll: true })
  })
  return {
    onFocus: ({ target }: FocusEvent<HTMLElement>) => {
      const row = target.closest<HTMLElement>('[data-task-row]') // Not in a menu, which belongs to the button before it.
      if (row) last.current = { key: row.dataset.taskRow!, at: rows().indexOf(row), name: target.dataset.inRow ?? '' }
    },
    onBlur: ({ relatedTarget }: FocusEvent) => {
      if (!relatedTarget) last.current = undefined
    },
  }
}

function More({ workspace }: { workspace: string }) {
  const client = useQueryClient()
  const more = useChange({ mutationFn: () => liveOf(client, workspace).more(askMyWork), onError: fault => complain(<Reason fault={fault} />) })
  return (
    <div className="px-2 max-medium:px-4">
      <Button working={more.isPending} onClick={() => more.mutate()}>
        <FormattedMessage id="work.more" />
      </Button>
    </div>
  )
}
