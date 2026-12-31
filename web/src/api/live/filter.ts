import type { Condition, Sort, StatusItem, TaskItem } from '../gen/types'

/** What a filter depends on besides the task. Where the browser does not know something, the answer is undefined. */
export type Around = {
  me: string
  timezone: string
  now: Date
  categoryOf: (status: string) => StatusItem['category'] | undefined
  isArchived: (project: string) => boolean | undefined
  /** The options of an extra field to choose one from, in their order; undefined for the other kinds. */
  optionsOf?: (field: string) => string[] | undefined
}

const formats = new Map<string, Intl.DateTimeFormat>()

/** The day that somebody in this time zone has at that moment, like 2027-03-01. */
export function dayAt(moment: Date, timezone: string) {
  let format = formats.get(timezone)
  if (!format) {
    format = new Intl.DateTimeFormat('en-US', { timeZone: timezone, year: 'numeric', month: '2-digit', day: '2-digit' })
    formats.set(timezone, format)
  }
  const part = Object.fromEntries(format.formatToParts(moment).map(p => [p.type, p.value]))
  return `${part.year!.padStart(4, '0')}-${part.month}-${part.day}`
}

/** A date and the relative days of a filter. A week begins on Monday. */
function dayOf(value: unknown, today: string) {
  const day = new Date(`${today}T00:00:00Z`)
  const relative = /^today(?:([+-]\d{1,4}))?$/.exec(String(value))
  if (relative) day.setUTCDate(day.getUTCDate() + Number(relative[1] ?? 0))
  else if (value === 'week_start') day.setUTCDate(day.getUTCDate() - ((day.getUTCDay() + 6) % 7))
  else if (value === 'month_start') day.setUTCDate(1)
  else return String(value)
  return day.toISOString().slice(0, 10)
}

function holds({ field, op, values = [] }: Condition, task: TaskItem, around: Around): boolean | undefined {
  const oneOf = (value: unknown) => values.some(v => v === value || (v === 'me' && value === around.me && /^(assignee|created_by)$/.test(field)))
  const isIn = (value: unknown) => (op === 'empty' ? value === null : op === 'not_empty' ? value !== null : oneOf(value) === (op === 'in'))
  const isWhen = (day: string | null) => {
    if (op === 'empty' || op === 'not_empty') return (day === null) === (op === 'empty')
    if (day === null) return op === 'not_before'
    const [from, to] = values.map(v => dayOf(v, dayAt(around.now, around.timezone))) as [string, string]
    return op === 'before' ? day < from : op === 'after' ? day > from : op === 'on' ? day === from : op === 'not_before' ? day >= from : day >= from && day <= to
  }
  const dayIn = (moment: string | null) => moment && dayAt(new Date(moment), around.timezone)
  switch (field) {
    case 'project':
      return isIn(task.project_id)
    case 'status':
      return isIn(task.status_id)
    case 'status_category': {
      const category = around.categoryOf(task.status_id)
      return category && isIn(category)
    }
    case 'type':
      return isIn(task.type_id)
    case 'priority':
      return isIn(task.priority)
    case 'assignee':
      return isIn(task.assignee_id)
    case 'created_by':
      return isIn(task.created_by)
    case 'parent':
      return isIn(task.parent_id)
    case 'label': {
      const has = (label: unknown) => task.label_ids.includes(label as string)
      if (op === 'empty' || op === 'not_empty') return (task.label_ids.length === 0) === (op === 'empty')
      return op === 'all_of' ? values.every(has) : values.some(has) === (op === 'any_of')
    }
    case 'start_date':
    case 'due_date':
      return isWhen(task[field])
    case 'created_at':
    case 'updated_at':
    case 'completed_at':
      return isWhen(dayIn(task[field]))
  }
  return undefined // A text can stand in the description, which a list does not hold. Extra fields are left to the server too.
}

/** The same rules as in the server, see testdata/filters.json. Undefined: only the server knows. */
export function matches(filter: Condition[], task: TaskItem, around: Around): boolean | undefined {
  if (task.deleted_at) return false
  const all = filter.map(c => holds(c, task, around))
  if (!filter.some(c => c.field === 'project' && c.op === 'in')) {
    const archived = around.isArchived(task.project_id)
    all.push(archived === undefined ? undefined : !archived)
  }
  return all.includes(false) ? false : all.includes(undefined) ? undefined : true
}

// The server leaves out zeros at the end of a second, so that as a text 5.12 would come before 5.1.
const exact = (moment: string | null) => moment && moment.slice(0, 19) + moment.slice(20, -1).padEnd(6, '0')

const keys: Record<string, ((t: TaskItem) => string | number | null)[]> = {
  rank: [t => t.rank],
  key: [t => t.key.slice(0, t.key.lastIndexOf('-')), t => t.number],
  priority: [t => t.priority],
  start_date: [t => t.start_date],
  due_date: [t => t.due_date],
  created_at: [t => exact(t.created_at)],
  updated_at: [t => exact(t.updated_at)],
  completed_at: [t => exact(t.completed_at)],
}

const extra = (id: string, optionsOf?: Around['optionsOf']) => {
  const options = optionsOf?.(id)
  return (t: TaskItem) => {
    const value = t.custom[id] as string | number | undefined
    return value === undefined ? null : options ? options.indexOf(value as string) : value
  }
}

/** The order of a list, as the server sorts it: what is empty comes last in both directions, and the id decides at the end. */
export function order(filter: Condition[], sort: Sort[] = [], optionsOf?: Around['optionsOf']) {
  const chosen = filter.filter(c => c.field === 'project' && c.op === 'in')
  const hasOneProject = chosen.length === 1 && chosen[0]!.values?.length === 1
  const by: Sort[] = sort.length ? sort : [hasOneProject ? { field: 'rank', direction: 'asc' } : { field: 'updated_at', direction: 'desc' }]
  return (a: TaskItem, b: TaskItem) => {
    for (const { field, direction } of by)
      for (const key of keys[field] ?? [extra(field.slice(7), optionsOf)]) {
        const [x, y] = [key(a), key(b)]
        if (x === y) continue
        if (x === null) return 1
        if (y === null) return -1
        return x < y === (direction === 'asc') ? -1 : 1
      }
    return a.id < b.id ? -1 : a.id > b.id ? 1 : 0
  }
}
