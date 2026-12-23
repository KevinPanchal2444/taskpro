import type { Category, Swatch } from '../ui/StatusBox'
import { addDays, daysBetween, today } from '../features/tasks/dates'
import { createStore } from '../ui/store'

// Invented tasks of an invented depot. Their dates count from today, so that the prototype looks the same on every day.

export type StatusId = 'todo' | 'doing' | 'wait' | 'done'
export type Status = { id: StatusId; name: string; category: Category; colour: Swatch }
export const statuses: Status[] = [
  { id: 'todo', name: 'To do', category: 'todo', colour: 'gray' },
  { id: 'doing', name: 'In progress', category: 'in_progress', colour: 'blue' },
  { id: 'wait', name: 'Waiting for others', category: 'in_progress', colour: 'amber' },
  { id: 'done', name: 'Done', category: 'done', colour: 'green' },
]
export const statusOf = (id: StatusId) => statuses.find(s => s.id === id)!

export const labels: Record<string, Swatch> = { Safety: 'red', Purchase: 'violet', Building: 'cyan' }
export const projects: Record<string, string> = { OPS: 'Operations', WEB: 'Website' }
export const team = ['Asha', 'Tom', 'Ines']
export const me = 'Asha'

export type Task = {
  key: string
  title: string
  status: StatusId
  due: string | null
  assignee: string
  priority: 'high' | 'urgent' | null
  labels: string[]
  text: string
  subtasks: { name: string; done: boolean }[]
  comments: { time: string; who: string; text: string }[]
}

const day = (count: number) => addDays(today(), count)
const task = (key: string, title: string, status: StatusId, due: number | null, assignee: string, more: Partial<Task> = {}): Task => ({
  key,
  title,
  status,
  due: due === null ? null : day(due),
  assignee,
  priority: null,
  labels: [],
  text: '',
  subtasks: [],
  comments: [],
  ...more,
})
const open = (...names: string[]) => names.map(name => ({ name, done: false }))

export const tasks = createStore<Task[]>([
  task('OPS-18', 'Renew the lift inspection', 'wait', -5, 'Asha', {
    priority: 'urgent',
    labels: ['Safety'],
    text: 'The certificate in the lift has run out. The inspector needs the key to the machine room.',
    comments: [{ time: '09:12', who: 'Tom', text: 'The inspector calls back after the holidays.' }],
  }),
  task('OPS-21', 'Order road salt for the yard', 'todo', -2, 'Asha', { labels: ['Purchase'], text: 'Forty bags, delivered to the back gate.' }),
  task('OPS-12', 'Replace the water filter in the second-floor kitchen', 'todo', 0, 'Asha', {
    priority: 'high',
    labels: ['Building'],
    text: 'The filter under the sink is two months over its date. Shut the valve on the left first, it is stiff.',
    subtasks: [{ name: 'Check the type of cartridge', done: true }, ...open('Order two cartridges', 'Write the date on the housing')],
    comments: [{ time: '14:05', who: 'Tom', text: 'The old cartridge is a type B. Can you check what we have in the store?' }],
  }),
  task('WEB-4', 'Move the opening hours to the start page', 'doing', 0, 'Asha', {
    text: 'Visitors look for them first. They stand on the contact page today.',
    comments: [{ time: '08:50', who: 'Ines', text: 'The hours for the holidays are different. I send them to you.' }],
  }),
  task('OPS-7', 'Repair the light at the loading bay', 'doing', 1, 'Tom', {
    labels: ['Building', 'Safety'],
    text: 'It flickers when it rains. Probably the seal.',
  }),
  task('OPS-25', 'Collect the meter readings', 'todo', 5, 'Asha', {
    text: 'The supplier wants them before the end of the month.',
    subtasks: open('Water, main building', 'Water, yard', 'Power, main building', 'Power, workshop', 'Gas', 'Heat'),
  }),
  task('OPS-9', 'Compare the three quotes for new fire doors', 'doing', 7, 'Asha', {
    priority: 'high',
    labels: ['Purchase'],
    text: 'Fitting must be part of the price. The cheapest one leaves it out.',
    comments: [
      { time: '10:20', who: 'Ines', text: 'The second firm can come in January.' },
      { time: '11:40', who: 'Tom', text: 'Ask them about the closers too.' },
    ],
  }),
  task('WEB-11', 'Check the contact form with a screen reader', 'todo', 16, 'Asha', { text: 'With NVDA and with VoiceOver.' }),
  task('WEB-9', 'New photos of the yard', 'wait', 9, 'Ines', { text: 'The photographer waits for dry weather.' }),
  task('WEB-2', 'Correct the phone number in the footer', 'done', -6, 'Tom'),
  task('OPS-30', 'Find a new supplier for work gloves', 'todo', null, 'Asha', { labels: ['Purchase'], text: 'The old one no longer has size 11.' }),
  task('OPS-3', 'Clean the gutters on the north side', 'done', -7, 'Tom', { labels: ['Building'] }),
  task('OPS-16', 'Return the rented scaffold', 'done', -6, 'Ines'),
])

export const projectOf = (t: Task) => t.key.slice(0, t.key.indexOf('-'))
export const isLate = (t: Task, now = today()) => t.due !== null && t.status !== 'done' && daysBetween(now, t.due) < 0
export const findTask = (key: string | undefined) => tasks.get().find(t => t.key === key)

export function changeTask(key: string, change: Partial<Task>) {
  tasks.set(all => all.map(t => (t.key === key ? { ...t, ...change } : t)))
}

/** Puts a task into a status, before another task or at the end. The order in the list is the order on the board. */
export function moveTask(all: Task[], key: string, status: StatusId, before?: string): Task[] {
  const moved = all.find(t => t.key === key)
  if (!moved || before === key) return all
  const rest = all.filter(t => t !== moved)
  const at = rest.findIndex(t => t.key === before)
  return rest.toSpliced(at < 0 ? rest.length : at, 0, { ...moved, status })
}

export function createTask(project: string, fields: Pick<Task, 'title' | 'status' | 'assignee' | 'due'>) {
  const numbers = tasks
    .get()
    .filter(t => projectOf(t) === project)
    .map(t => Number(t.key.slice(project.length + 1)))
  const key = `${project}-${Math.max(0, ...numbers) + 1}`
  tasks.set(all => [...all, { ...task(key, '', 'todo', null, me), ...fields }])
  return key
}
