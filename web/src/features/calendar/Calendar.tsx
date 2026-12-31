import { useSuspenseQueries } from '@tanstack/react-query'
import { useMemo, useState, type KeyboardEvent, type MouseEvent, type ReactNode } from 'react'
import { FormattedMessage, useIntl } from 'react-intl'
import { Area } from '../../api/Area'
import type { ProjectBody, TaskItem, WorkspaceBody } from '../../api/gen/types'
import { queries } from '../../api/queries'
import { Button, plainClass } from '../../ui/Button'
import { Glide, withoutGliding } from '../../ui/Glide'
import { Icon } from '../../ui/Icon'
import { Loading } from '../../ui/Loading'
import { boardKeys, useDrag, useFocused, withPlace, type Column, type Place } from '../board'
import { useNarrow } from '../navigation'
import { addDays, useChangeTask, useMore, useProjectsOf, useShown, useToday, useWords } from '../tasks'
import { askCalendar, daysOf, stepFrom } from './days'
import { Line } from './Line'

type Props = { workspace: WorkspaceBody; /** Without one the tasks come from every project. */ project?: ProjectBody }
type Day = Column<{ id: string }>

/** More than so many tasks on a day of a month fold into "+3". */
const most = 4
/** The tasks without a date are the last column. Its name is no day. */
const undatedId = ''

/** Tasks on the days on which they are due. The head stays while another month loads, so that one can go on pressing. */
export function Calendar({ workspace, project }: Props) {
  const { shown, show } = useShown()
  const { formatMessage, formatDate, formatDateTimeRange } = useIntl()
  const today = useToday()
  const { span, day = today } = shown
  const days = useMemo(() => daysOf(day, span), [day, span])
  const [from, to] = [`${days[0]}T12:00`, `${days.at(-1)}T12:00`]
  const go = (to: string) => show({ day: daysOf(to, span).includes(today) && (span || to.slice(0, 7) === today.slice(0, 7)) ? undefined : to })
  const step = (way: 1 | -1) => (
    <button
      type="button"
      className={`${plainClass} max-medium:size-[2.75rem]`}
      aria-label={formatMessage({ id: `calendar.${span ?? 'month'}.${way > 0 ? 'next' : 'previous'}` })}
      onClick={() => go(stepFrom(day, way, span))}
    >
      <Icon name="caret-left" className={way > 0 ? 'rotate-180 text-[1.125rem]' : undefined} />
    </button>
  )
  return (
    <>
      <div className="flex flex-wrap items-center gap-x-2 gap-y-1 px-4 pb-2">
        <h2 className="min-w-[10rem] text-interface font-[600] tracking-[0]" aria-live="polite">
          {span ? formatDateTimeRange(new Date(from), new Date(to), { day: 'numeric', month: 'long', year: 'numeric' }) : formatDate(`${day}T12:00`, { month: 'long', year: 'numeric' })}
        </h2>
        {step(-1)}
        {step(1)}
        <Button onClick={() => show({ day: undefined })}>
          <FormattedMessage id="day.today" />
        </Button>
        <div role="group" aria-label={formatMessage({ id: 'calendar.span' })} className="ms-auto flex gap-[2px]">
          {([undefined, 'week'] as const).map(s => (
            <button
              key={s ?? 'month'}
              type="button"
              aria-pressed={span === s}
              className="min-h-control-list rounded-control px-3 font-[500] text-muted [transition:color_var(--time-quick)] hover:text-ink aria-pressed:bg-ink/8 aria-pressed:text-ink max-medium:min-h-[2.75rem]"
              onClick={() => show({ span: s })}
            >
              <FormattedMessage id={`calendar.${s ?? 'month'}`} />
            </button>
          ))}
        </div>
      </div>
      <Area failed={<FormattedMessage id="tasks.failed" />}>
        <Days {...{ workspace, project, days, today }} month={span ? undefined : day.slice(0, 7)} />
      </Area>
    </>
  )
}

function Days({ workspace: { id: workspace }, project, days, today, month }: Props & { days: string[]; today: string; month?: string }) {
  const { shown, show } = useShown()
  const { filter, task: open } = shown
  const isNarrow = useNarrow()
  const asked = useMemo(() => askCalendar(project?.id, { filter, day: month ? `${month}-01` : days[0], span: month ? undefined : 'week' }, today), [project?.id, filter, month, days, today])
  const [{ data: dated }, { data: undated }] = useSuspenseQueries({ queries: [queries.tasks(workspace, asked.dated), queries.tasks(workspace, asked.undated)] })
  const [due, free] = [dated.sections[0]!, undated.sections[0]!]
  // shortcut: every task of the month is loaded, until somebody has thousands due in one month
  const rest = useMore(workspace, asked.dated, !!due.next)
  const [wanted, setWanted] = useState(100)
  const moreFree = useMore(workspace, asked.undated, !!free.next && free.items.length < wanted)
  const all = useMemo(() => [...due.items, ...free.items], [due.items, free.items])
  const words = useWords(workspace, project?.id)
  const projects = useProjectsOf(workspace, project, all)
  const change = useChangeTask(workspace, { statuses: [...projects.values()].flatMap(p => p.statuses), fields: [] }, words)
  const keepFocus = useFocused(3000)
  const [stop, setStop] = useState<string>()
  const [unfolded, setUnfolded] = useState<ReadonlySet<string>>(new Set())
  const unfold = (day: string) => setUnfolded(old => new Set(old).add(day))

  const columns = useMemo<Day[]>(() => {
    const byDay = Map.groupBy(due.items, t => t.due_date)
    const column = (id: string, items: TaskItem[], total = items.length): Day => ({ status: { id }, items, total, next: null })
    return [...days.map(day => column(day, byDay.get(day) ?? [])), column(undatedId, free.items, free.total)]
  }, [days, due.items, free])
  const taskOf = (id?: string) => all.find(t => t.id === id)
  const mayEdit = (task?: TaskItem) => !!task && !!projects.get(task.project_id)?.permissions.includes('tasks.edit')

  const go = ({ id, status: day }: Place) => {
    const task = taskOf(id)
    if (task && mayEdit(task) && (task.due_date ?? undatedId) !== day) void change(task, 'due_date', day || null)
  }
  const { place, onPointerDown, onClickCapture } = useDrag(columns, isNarrow ? undefined : go)
  const cardAt = (target: EventTarget) => (target as Element).closest<HTMLElement>('[data-card]')?.dataset.card
  const openTask = (id: string) => show({ task: taskOf(id)?.key }, false)

  // A day shows its first tasks, and the one that is in the hand.
  const shownDays = withPlace(columns, place).map(c => {
    const isFolded = !!month && !isNarrow && !!c.status.id && c.items.length > most && !unfolded.has(c.status.id)
    return { ...c, items: isFolded ? c.items.filter((t, at) => at < most || t.id === place?.id) : c.items, hidden: isFolded ? c.items.length - most : 0 }
  })
  const first = shownDays.find(c => c.items.length)?.items[0]!.id
  const stopHere = shownDays.some(c => c.items.some(t => t.id === stop)) ? stop : first

  const onKeyDown = (e: KeyboardEvent<HTMLElement>) => {
    const step = { ArrowRight: 1, ArrowLeft: -1, ArrowDown: 7, ArrowUp: -7 }[e.key]
    if (!e.ctrlKey || !e.shiftKey) return boardKeys(e, shownDays, { onOpen: openTask })
    const task = taskOf((e.target as HTMLElement).dataset.card)
    if (!step || !task) return
    e.preventDefault()
    if (!mayEdit(task)) return
    const day = task.due_date ? addDays(task.due_date, step) : today
    keepFocus(task.id)
    withoutGliding(() => {
      unfold(day)
      go({ id: task.id, status: day })
    })
    if (!days.includes(day)) show({ day })
  }
  const onClick = (e: MouseEvent) => {
    const id = cardAt(e.target)
    if (id) openTask(id)
  }

  if (all.length && !projects.size) return <Loading />
  const lines = (c: Day) => (
    <ol className="flex flex-col gap-[2px]">
      {c.items.map(t => {
        const status = projects.get(t.project_id)?.statuses.find(s => s.id === t.status_id)
        return status && <Line key={t.id} task={t} status={status} isOpen={open === t.key} isHeld={place?.id === t.id} isStop={stopHere === t.id} mayMove={!isNarrow && mayEdit(t)} />
      })}
    </ol>
  )
  const undatedPart = shownDays.at(-1)!
  const dayParts = shownDays.slice(0, -1).filter(c => !isNarrow || c.items.length || (c.status.id === today && (!month || today.startsWith(month))))
  return (
    <Glide key={days[0]}>
      <div
        className="@container flex min-h-0 flex-1 flex-col overflow-auto px-3 pb-3 max-medium:px-4 max-medium:pb-[6rem]"
        data-board
        data-calendar
        role="presentation"
        onPointerDown={e => mayEdit(taskOf(cardAt(e.target))) && onPointerDown(e)}
        onClickCapture={onClickCapture}
        onClick={onClick}
        onFocus={e => setStop(old => cardAt(e.target) ?? old)}
        onContextMenu={e => place && e.preventDefault()}
        onKeyDown={onKeyDown}
      >
        {rest.isFailed && <NotLoaded onAgain={rest.again} />}
        <div className="flex min-h-full flex-none flex-col gap-3 @min-[60rem]:flex-row">
          {isNarrow ? (
            <div className="flex flex-col gap-4">
              {!due.items.length && (
                <p className="text-muted">
                  <FormattedMessage id="calendar.empty" />
                </p>
              )}
              {dayParts.map(c => (
                <DayPart key={c.status.id} day={c.status.id} isToday={c.status.id === today} isList>
                  {lines(c)}
                </DayPart>
              ))}
            </div>
          ) : (
            <div className="grid min-w-0 flex-1 auto-rows-[minmax(7.5rem,1fr)] grid-cols-7 grid-rows-[auto] overflow-clip rounded-card bg-sheet shadow-card">
              {days.slice(0, 7).map(day => (
                <Weekday key={day} day={day} />
              ))}
              {dayParts.map(c => (
                <DayPart key={c.status.id} day={c.status.id} isToday={c.status.id === today} isOther={!!month && !c.status.id.startsWith(month)}>
                  {lines(c)}
                  {c.hidden > 0 && <Folded count={c.hidden} day={c.status.id} onOpen={() => unfold(c.status.id)} />}
                </DayPart>
              ))}
            </div>
          )}
          {(undatedPart.total > 0 || place) && (
            <section className="flex min-w-0 flex-none flex-col gap-1 @min-[60rem]:w-[14rem]" data-column={undatedId} aria-labelledby="calendar-undated">
              <h3 id="calendar-undated" className="flex gap-2 px-2 py-1 text-interface font-[600] tracking-[0]">
                <FormattedMessage id="calendar.undated" />
                <span className="font-[400] text-muted tabular-nums">{undatedPart.total}</span>
              </h3>
              {lines(undatedPart)}
              {moreFree.isFailed && <NotLoaded onAgain={moreFree.again} />}
              {free.next && !moreFree.isFailed && (
                <Button working={free.items.length < wanted} onClick={() => setWanted(free.items.length + 100)}>
                  <FormattedMessage id="board.more" values={{ count: Math.min(100, (free.total ?? 0) - free.items.length) }} />
                </Button>
              )}
            </section>
          )}
        </div>
      </div>
    </Glide>
  )
}

function Weekday({ day }: { day: string }) {
  const { formatDate } = useIntl()
  return (
    <div className="sticky top-0 z-1 truncate border-be border-line-strong bg-sheet px-2 py-1 text-small font-[500] text-muted" aria-hidden="true">
      {formatDate(`${day}T12:00`, { weekday: 'short' })}
    </div>
  )
}

/** One day: a cell of the month, or a part of the list on narrow screens. */
function DayPart({ day, isToday, isOther, isList, children }: { day: string; isToday: boolean; isOther?: boolean; isList?: boolean; children: ReactNode }) {
  const { formatDate, formatMessage } = useIntl()
  const date = `${day}T12:00`
  const name = formatDate(date, { weekday: 'long', day: 'numeric', month: 'long' })
  const markClass = `w-fit rounded-control px-[0.375rem] text-small tabular-nums ${isToday ? 'bg-marker font-[620] text-on-marker' : isOther ? 'text-muted' : 'font-[500]'}`
  return (
    <div
      role="group"
      data-column={day}
      aria-label={isToday ? `${formatMessage({ id: 'day.today' })}, ${name}` : name}
      aria-current={isToday ? 'date' : undefined}
      className={isList ? 'flex flex-col gap-1' : 'flex min-w-0 flex-col gap-[2px] border-e border-be border-line p-1 nth-[7n]:border-e-0'}
    >
      <time dateTime={day} aria-hidden="true" className={isList ? `${markClass} -ms-[0.375rem] py-[2px]` : markClass}>
        {isList ? name : formatDate(date, day.endsWith('-01') ? { day: 'numeric', month: 'short' } : { day: 'numeric' })}
      </time>
      {children}
    </div>
  )
}

function Folded({ count, day, onOpen }: { count: number; day: string; onOpen: () => void }) {
  const { formatMessage, formatDate } = useIntl()
  return (
    <button
      type="button"
      className="min-h-[1.5rem] w-fit rounded-control px-[0.375rem] text-small font-[500] text-muted tabular-nums hover:bg-hover hover:text-ink"
      aria-label={formatMessage({ id: 'calendar.more' }, { count, day: formatDate(`${day}T12:00`, { day: 'numeric', month: 'long' }) })}
      onClick={onOpen}
    >
      +{count}
    </button>
  )
}

const NotLoaded = ({ onAgain }: { onAgain: () => void }) => (
  <div role="alert" className="flex items-center gap-3 px-2 pb-2">
    <FormattedMessage id="list.more.failed" />
    <Button onClick={onAgain}>
      <FormattedMessage id="action.try_again" />
    </Button>
  </div>
)
