import { changeTask, labels, moveTask, projectOf, statuses, statusOf, tasks, team, type StatusId, type Task } from '../../demo/tasks'
import { Icon } from '../../ui/Icon'
import type { Choice } from '../../ui/Menu'
import { announce, say } from '../../ui/messages'
import { Face, PriorityMark, SwatchLabel } from '../../ui/small'
import { StatusBox } from '../../ui/StatusBox'
import { addDays, dueText, nextMonday, shortDay, today } from './dates'

export const lateClass = 'font-[560] text-danger'
export const tickClass =
  'group/tick grid size-control-list place-items-center rounded-control [transition:background_var(--time-quick),scale_var(--time-press)_var(--curve-arrive)] hover:bg-ink/7 active:scale-97'

export function Status({ id }: { id: StatusId }) {
  const { name, category, colour } = statusOf(id)
  return (
    <>
      <StatusBox category={category} colour={colour} />
      {name}
    </>
  )
}

export function Due({ task }: { task: Task }) {
  if (!task.due) return null
  const late = task.status !== 'done' && task.due < today()
  if (task.status === 'done') return <span>{shortDay(task.due)}</span>
  return <span className={late ? lateClass : undefined}>{dueText(task.due)}</span>
}

export const statusChoices: Choice<StatusId>[] = statuses.map(s => ({ value: s.id, text: <Status id={s.id} /> }))
export const personChoices: Choice<string>[] = team.map(name => ({
  value: name,
  typed: name,
  text: (
    <>
      <Face name={name} />
      {name}
    </>
  ),
}))
export const priorityChoices: Choice<Task['priority']>[] = [
  { value: 'urgent', text: <PriorityMark priority="urgent" /> },
  { value: 'high', text: <PriorityMark priority="high" /> },
  { value: null, text: 'None' },
]
export const labelChoices: Choice<string | null>[] = [
  ...Object.entries(labels).map(([name, colour]) => ({ value: name, text: <SwatchLabel name={name} colour={colour} /> })),
  { value: null, text: 'No label' },
]
export function dueChoices(): Choice<string | null>[] {
  const now = today()
  const days: [string, string][] = [
    ['Today', now],
    ['Tomorrow', addDays(now, 1)],
    ['Next Monday', nextMonday(now)],
    ['In two weeks', addDays(now, 14)],
  ]
  return [...days.map(([text, value]) => ({ text, value, hint: shortDay(value) })), { text: 'No date', value: null }]
}

/** Changes a field and offers to take it back. */
export function setField<K extends 'assignee' | 'due' | 'priority' | 'labels'>(task: Task, field: K, value: Task[K]) {
  const old = task[field]
  const text = {
    assignee: `${task.key} belongs to ${value} now`,
    due: value ? `${task.key} is due on ${shortDay(String(value))}` : `${task.key} has no date any more`,
    priority: value ? `${task.key} has priority ${value}` : `${task.key} has no priority any more`,
    labels: String(value) ? `${task.key} has the label ${value}` : `${task.key} has no label any more`,
  }[field]
  changeTask(task.key, { [field]: value })
  say(text, { name: 'Undo', run: () => changeTask(task.key, { [field]: old }) })
}

/** Moves a task, tells screen readers where it is now, and offers to take a new status back. */
export function move(key: string, status: StatusId, before?: string) {
  const old = tasks.get()
  const task = old.find(t => t.key === key)
  if (!task) return
  tasks.set(all => moveTask(all, key, status, before))
  const column = tasks.get().filter(t => t.status === status && projectOf(t) === projectOf(task))
  announce(`${key} moved to ${statusOf(status).name}, position ${column.findIndex(t => t.key === key) + 1} of ${column.length}`)
  if (task.status === status) return
  const next = old[old.indexOf(task) + 1]?.key
  say(`${key} is now ${statusOf(status).name}`, { name: 'Undo', run: () => tasks.set(all => moveTask(all, key, task.status, next)) })
}

/** The box as a button: one press finishes the task, a second one takes it back. */
export function Tick({ done, title, onPress }: { done: boolean; title: string; onPress: () => void }) {
  return (
    <button className={tickClass} onClick={onPress} aria-label={`${done ? 'Take back' : 'Finish'}: ${title}`}>
      <StatusBox category={done ? 'done' : 'todo'} colour={done ? 'green' : 'gray'} />
    </button>
  )
}

export const Down = () => <Icon name="caret-down" className="text-[0.75rem] text-muted" />
