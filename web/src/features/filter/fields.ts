import type { Condition } from '../../api/gen/types'

/** How one says what a field must be: by choosing, with days, by the key of a task, or with words. */
type Kind = 'people' | 'labels' | 'project' | 'status' | 'category' | 'type' | 'priority' | 'day' | 'moment' | 'task' | 'text'

/**
 * The fields that a filter knows, in the order in which they are offered, as in server/internal/filter. A new one needs a line
 * here and its name `filter.field.…`.
 */
export const fields = {
  project: { kind: 'project' },
  status: { kind: 'status' },
  status_category: { kind: 'category' },
  assignee: { kind: 'people', mayBeEmpty: true },
  priority: { kind: 'priority' },
  due_date: { kind: 'day', mayBeEmpty: true },
  start_date: { kind: 'day', mayBeEmpty: true },
  label: { kind: 'labels', mayBeEmpty: true },
  type: { kind: 'type' },
  text: { kind: 'text' },
  created_by: { kind: 'people' },
  parent: { kind: 'task', mayBeEmpty: true },
  created_at: { kind: 'moment' },
  updated_at: { kind: 'moment' },
  completed_at: { kind: 'moment', mayBeEmpty: true },
} satisfies Record<string, { kind: Kind; mayBeEmpty?: boolean }>
export type FieldName = keyof typeof fields
export const allFields = Object.keys(fields) as FieldName[]
/** The page of a project has chosen that already, and across projects there are no common statuses. */
export const fieldsFor = (hasProject: boolean) => allFields.filter(f => f !== (hasProject ? 'project' : 'status'))
export const isField = (name: string): name is FieldName => Object.hasOwn(fields, name)

const empty = ['empty', 'not_empty'] as const
const byKind = {
  choice: ['in', 'not_in'],
  labels: ['any_of', 'all_of', 'none_of'],
  day: ['before', 'not_before', 'after', 'on', 'between'],
  moment: ['before', 'not_before', 'after', 'between'],
  text: ['contains'],
} as const
export type Op = (typeof byKind)[keyof typeof byKind][number] | (typeof empty)[number]

export function opsOf(name: FieldName): Op[] {
  const { kind, mayBeEmpty }: { kind: Kind; mayBeEmpty?: boolean } = fields[name]
  return [...byKind[kind in byKind ? (kind as keyof typeof byKind) : 'choice'], ...(mayBeEmpty ? empty : [])]
}
export const isOp = (name: FieldName, op: string): op is Op => (opsOf(name) as string[]).includes(op)

const hasNoValues = (op: string) => op === 'empty' || op === 'not_empty'
/** How many days a condition needs. */
export const daysOf = (op: string) => (hasNoValues(op) ? 0 : op === 'between' ? 2 : 1)

/** What somebody gets who adds a condition: most often one asks for what is overdue. */
export function newCondition(field: FieldName): Condition {
  const { kind } = fields[field]
  const op = opsOf(field)[0]!
  return { field, op, values: kind === 'day' || kind === 'moment' ? ['today'] : [] }
}

/** The same with another word for how, as far as the values make sense there. */
export function withOp({ field, op, values = [] }: Condition, to: Op): Condition {
  if (hasNoValues(to)) return { field, op: to }
  if (!isField(field) || !/^(day|moment)$/.test(fields[field].kind)) return { field, op: to, values }
  const [from = 'today', until = from] = hasNoValues(op) ? [] : values
  return { field, op: to, values: [from, until].slice(0, daysOf(to)) }
}

/** One without a value is still being written, and the server is not asked yet. What it does not know at all came with the address. */
export const isComplete = ({ field, op, values = [] }: Condition) => values.length > 0 || !isField(field) || !isOp(field, op) || hasNoValues(op)
