import { Link } from '@tanstack/react-router'
import { useRef, useState, type KeyboardEvent, type PointerEvent } from 'react'
import { changeTask, me, projectOf, projects, statusOf, tasks, type StatusId, type Task } from '../../demo/tasks'
import { Glide, isCalm, timing } from '../../ui/Glide'
import { Icon } from '../../ui/Icon'
import { say } from '../../ui/messages'
import { MarginPart, PriorityMark } from '../../ui/small'
import { StatusBox } from '../../ui/StatusBox'
import { PageHead } from '../navigation'
import { dayOfMonth, today, weekday } from './dates'
import { Due } from './fields'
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
        <section className="part">
          <header>Today</header>
          <div className="empty">
            <p>Nobody has given you a task yet, and you have not taken one.</p>
            <Link className="button" to="/w/$slug/p/$project" params={{ slug: 'depot', project: 'OPS' }}>
              Look at Operations
            </Link>
          </div>
        </section>
      ) : (
        <Glide>
          <div className="glide" role="presentation" onKeyDown={stepThroughTitles}>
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

function GroupName({ group: { name, day } }: { group: Group }) {
  if (name === 'overdue') return <span className="late">Overdue</span>
  if (name === 'later') return 'Later'
  if (!day) return 'No date'
  const date = (
    <>
      <small>{weekday(day)}</small> <span className="day">{dayOfMonth(day)}</span>
    </>
  )
  if (day !== today()) return date
  return (
    <>
      <span className="mark">{date}</span>
      <span className="hidden-text">Today</span>
    </>
  )
}

function stepThroughTitles(e: KeyboardEvent<HTMLElement>) {
  const step = { j: 1, ArrowDown: 1, k: -1, ArrowUp: -1 }[e.key]
  if (!step || e.ctrlKey || e.metaKey || e.altKey) return
  const titles = [...e.currentTarget.querySelectorAll<HTMLElement>('.title')]
  const row = (e.target as Element).closest('.row')
  const next = titles[titles.findIndex(t => row?.contains(t)) + step]
  if (!next) return
  e.preventDefault()
  next.focus()
}

function TaskRow({ task, dated, onTick }: { task: Task; dated: boolean; onTick: () => void }) {
  const { open, show } = useOpenTask()
  const { category, colour, name } = statusOf(task.status)
  const done = task.status === 'done'
  return (
    <li className="swipe" data-glide={task.key} {...usePull(onTick)}>
      <span className="pull">
        <Icon name="check" />
      </span>
      <div className={`row ${open === task.key ? 'here' : ''} ${done ? 'gone' : ''}`}>
        <button className="tick" onClick={onTick} aria-label={`${done ? 'Take back' : 'Finish'}: ${task.title}`}>
          <StatusBox category={category} colour={colour} />
        </button>
        <button className="title" data-open={task.key} onClick={() => show(task.key)}>
          <span>{task.title}</span>
        </button>
        <span className="facts">
          <span className="muted where">{projects[projectOf(task)]}</span>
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
    row.animate({ translate: [`${way}px`, '0'] }, isCalm() ? 1 : timing('move')).finished.finally(() => list.classList.remove('pulled'))
    if (finished && (way > 96 || (way > 24 && way / (performance.now() - time) > 0.5))) onDone()
  }
  return {
    onPointerDown: (e: PointerEvent<HTMLLIElement>) => {
      const row = e.currentTarget.querySelector<HTMLElement>('.row')
      if (e.pointerType === 'touch' && row && matchMedia('(max-width: 767px)').matches) start.current = { x: e.clientX, time: performance.now(), row, way: 0 }
    },
    onPointerMove: (e: PointerEvent<HTMLLIElement>) => {
      const pull = start.current
      if (!pull) return
      const way = e.clientX - pull.x
      if (way < 8 && !pull.way) return
      pull.way = Math.max(0, way < 120 ? way : 120 + (way - 120) / 4)
      e.currentTarget.classList.add('pulled')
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
