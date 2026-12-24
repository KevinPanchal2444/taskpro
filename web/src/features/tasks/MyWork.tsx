import { Link } from '@tanstack/react-router'
import { useRef, useState, type KeyboardEvent, type PointerEvent } from 'react'
import { changeTask, me, projectOf, projects, statusOf, tasks, type StatusId, type Task } from '../../demo/tasks'
import { buttonLooks } from '../../ui/Button'
import { Empty } from '../../ui/Empty'
import { Glide, isCalm, timing } from '../../ui/Glide'
import { Icon } from '../../ui/Icon'
import { say } from '../../ui/messages'
import { MarginPart, PriorityMark } from '../../ui/small'
import { StatusBox } from '../../ui/StatusBox'
import { PageHead } from '../navigation'
import { dayOfMonth, today, weekday } from './dates'
import { Due, lateClass, tickClass } from './fields'
import { groupByDue, type Group } from './groups'
import { NewTaskButton } from './NewTask'
import { useOpenTask } from './useOpenTask'

export function MyWork() {
  // What was finished here stays until the page is left, so that nothing jumps away under the pointer.
  const [finished, setFinished] = useState(new Map<string, StatusId>())
  const mine = tasks.use().filter(t => t.assignee === me && (t.status !== 'done' || finished.has(t.key)))

  const setDone = (task: Task) => {
    changeTask(task.key, { status: 'done' })
    setFinished(old => new Map(old).set(task.key, task.status))
    say(`Finished: ${task.title}`, { name: 'Undo', run: () => changeTask(task.key, { status: task.status }) })
  }
  const toggle = (task: Task) => (task.status === 'done' ? changeTask(task.key, { status: finished.get(task.key) ?? 'todo' }) : setDone(task))

  return (
    <>
      <PageHead title="My work" person={me}>
        <NewTaskButton />
      </PageHead>
      {mine.length === 0 ? (
        <MarginPart margin="Today" as="div">
          <Empty text="Nobody has given you a task yet, and you have not taken one.">
            <Link className={buttonLooks.normal} to="/w/$slug/p/$project" params={{ slug: 'depot', project: 'OPS' }}>
              Look at Operations
            </Link>
          </Empty>
        </MarginPart>
      ) : (
        <Glide>
          <div className="contents" role="presentation" onKeyDown={stepThroughTitles}>
            {groupByDue(mine, today()).map(group => (
              <MarginPart key={group.day ?? group.name} margin={<GroupName group={group} />}>
                {group.tasks.map(task => (
                  <TaskRow key={task.key} task={task} dated={group.name === 'day'} onTick={() => toggle(task)} />
                ))}
              </MarginPart>
            ))}
          </div>
        </Glide>
      )}
    </>
  )
}

const dayClass = 'max-medium:inline max-medium:text-[1rem] max-medium:leading-[1.5rem] max-medium:font-[600] max-medium:tracking-[0]'

function GroupName({ group: { name, day } }: { group: Group }) {
  if (name === 'overdue') return <span className={lateClass}>Overdue</span>
  if (name === 'later') return 'Later'
  if (!day) return 'No date'
  const isToday = day === today()
  const date = (
    <>
      <small className={`block text-small font-[400] ${dayClass} max-medium:me-[0.25rem] ${isToday ? 'text-inherit' : 'text-muted max-medium:text-inherit'}`}>
        {weekday(day)}
      </small>{' '}
      <span className={`block text-page leading-[1.75rem] font-[650] tracking-[-0.02em] tabular-nums ${dayClass}`} data-day>
        {dayOfMonth(day)}
      </span>
    </>
  )
  if (!isToday) return date
  return (
    <>
      <span className="mt-[-0.125rem] inline-block rounded-[10px] bg-marker px-[0.625rem] pt-[0.3125rem] pb-[0.375rem] text-on-marker max-medium:my-0 max-medium:ms-[-0.5rem] max-medium:rounded-[7px] max-medium:px-[0.5rem] max-medium:py-[0.125rem]">
        {date}
      </span>
      <span className="sr-only">Today</span>
    </>
  )
}

function stepThroughTitles(e: KeyboardEvent<HTMLElement>) {
  const step = { j: 1, ArrowDown: 1, k: -1, ArrowUp: -1 }[e.key]
  if (!step || e.ctrlKey || e.metaKey || e.altKey) return
  const titles = [...e.currentTarget.querySelectorAll<HTMLElement>('[data-open]')]
  const row = (e.target as Element).closest('[data-glide]')
  const next = titles[titles.findIndex(t => row?.contains(t)) + step]
  if (!next) return
  e.preventDefault()
  next.focus()
}

const rowClass =
  'relative grid min-h-[2.5rem] grid-cols-[var(--control-list)_minmax(0,1fr)_7rem_6rem_9rem] items-center gap-2 rounded-control ps-1 pe-3 [transition:background_var(--time-quick)] max-wide:grid-cols-[var(--control-list)_minmax(0,1fr)_6rem_8.5rem] max-medium:grid-cols-[3.25rem_minmax(0,1fr)] max-medium:items-start max-medium:gap-y-0 max-medium:rounded-none max-medium:bg-sheet max-medium:py-[0.625rem] max-medium:ps-0 max-medium:pe-4 wide:@max-page-wide/page:grid-cols-[var(--control-list)_minmax(0,1fr)_6rem_8.5rem] wide:@max-page-medium/page:grid-cols-[var(--control-list)_minmax(0,1fr)_1rem_auto]'

function TaskRow({ task, dated, onTick }: { task: Task; dated: boolean; onTick: () => void }) {
  const { open, show } = useOpenTask()
  const { category, colour, name } = statusOf(task.status)
  const done = task.status === 'done'
  return (
    <li className="group max-medium:relative max-medium:touch-pan-y max-medium:overflow-clip" data-glide={task.key} {...usePull(onTick)}>
      <span className="hidden max-medium:absolute max-medium:inset-0 max-medium:flex max-medium:items-center max-medium:bg-good max-medium:ps-[1.25rem] max-medium:text-sheet max-medium:group-not-data-pulled:invisible">
        <Icon name="check" />
      </span>
      <div className={`${rowClass} ${open === task.key ? 'medium:bg-selected' : 'medium:hover:bg-hover'}`} data-row>
        <button
          className={`${tickClass} max-medium:row-span-3 max-medium:-mt-3 max-medium:mb-0 max-medium:h-[3rem] max-medium:w-[3.25rem] max-medium:*:size-[1.375rem] max-medium:hover:bg-transparent`}
          onClick={onTick}
          aria-label={`${done ? 'Take back' : 'Finish'}: ${task.title}`}
        >
          <StatusBox category={category} colour={colour} />
        </button>
        <button
          className="min-h-[2rem] truncate rounded-[4px] max-medium:line-clamp-2 max-medium:min-h-0 max-medium:whitespace-normal"
          data-open={task.key}
          onClick={() => show(task.key)}
        >
          <span
            className={`[transition:background-size_var(--time-panel)_var(--curve-arrive),color_var(--time-panel)] ${done ? '[background:linear-gradient(currentColor,currentColor)_0_55%/100%_1px_no-repeat] text-muted' : '[background:linear-gradient(currentColor,currentColor)_0_55%/0_1px_no-repeat]'}`}
          >
            {task.title}
          </span>
        </button>
        <span className="contents max-medium:col-2 max-medium:flex max-medium:flex-wrap max-medium:gap-x-[0.75rem] max-medium:gap-y-0 max-medium:text-small max-medium:leading-[1.25rem] max-medium:text-muted max-medium:*:empty:hidden">
          <span className="text-muted max-wide:hidden max-medium:inline @max-page-wide/page:hidden">{projects[projectOf(task)]}</span>
          <span>
            <PriorityMark priority={task.priority} />
          </span>
          <span>{done ? 'Done' : dated ? name : <Due task={task} />}</span>
        </span>
      </div>
    </li>
  )
}

/** On touch a row is finished by pulling it to the right, slowly past the mark or with a flick. */
function usePull(onDone: () => void) {
  const start = useRef<{ x: number; time: number; row: HTMLElement; way: number } | null>(null)
  const pulled = useRef(false)
  const end = (e: PointerEvent<HTMLLIElement>, finished: boolean) => {
    const pull = start.current
    start.current = null
    if (!pull?.way) return
    const list = e.currentTarget
    const { row, way, time } = pull
    pulled.current = true
    setTimeout(() => (pulled.current = false), 60)
    row.style.translate = ''
    row.animate({ translate: [`${way}px`, '0'] }, isCalm() ? 1 : timing('move')).finished.finally(() => list.removeAttribute('data-pulled'))
    if (finished && (way > 96 || (way > 24 && way / (performance.now() - time) > 0.5))) onDone()
  }
  return {
    onPointerDown: (e: PointerEvent<HTMLLIElement>) => {
      const row = e.currentTarget.querySelector<HTMLElement>('[data-row]')
      if (e.pointerType === 'touch' && row && matchMedia('(max-width: 767px)').matches) start.current = { x: e.clientX, time: performance.now(), row, way: 0 }
    },
    onPointerMove: (e: PointerEvent<HTMLLIElement>) => {
      const pull = start.current
      if (!pull) return
      const way = e.clientX - pull.x
      if (way < 8 && !pull.way) return
      pull.way = Math.max(0, way < 120 ? way : 120 + (way - 120) / 4)
      e.currentTarget.dataset.pulled = ''
      pull.row.style.translate = `${pull.way}px`
    },
    onPointerUp: (e: PointerEvent<HTMLLIElement>) => end(e, true),
    onPointerCancel: (e: PointerEvent<HTMLLIElement>) => end(e, false),
    // The press at the end of a pull is not meant for what lies below the finger.
    onClickCapture: (e: { stopPropagation: () => void; preventDefault: () => void }) => {
      if (!pulled.current) return
      e.preventDefault()
      e.stopPropagation()
    },
  }
}
