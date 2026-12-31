import type { Condition, ProjectBody, UsedField } from '../../api/gen/types'
// Not through its index.ts, because that draws, and the tests of this file do not.
// eslint-disable-next-line no-restricted-imports
import { extraName, extraOf, extrasOf, isExtra, type ExtraName } from '../tasks/extra'

/** How one says what a field must be: by choosing, with days, by the key of a task, or with words. */
type Kind = 'people' | 'labels' | 'project' | 'status' | 'category' | 'type' | 'priority' | 'day' | 'moment' | 'task' | 'text' | 'number' | 'option' | 'options' | 'tick'
type Facts = { kind: Kind; mayBeEmpty?: boolean }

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
} satisfies Record<string, Facts>
type OwnField = keyof typeof fields
export type FieldName = OwnField | ExtraName
export const allFields = Object.keys(fields) as OwnField[]
/** The page of a project has chosen that already, and across projects there are no common statuses and no extra fields. */
export const fieldsFor = (project?: ProjectBody): FieldName[] => [...allFields.filter(f => f !== (project ? 'project' : 'status')), ...extrasOf(project).map(f => extraName(f.id))]
export const isOwn = (name: string): name is OwnField => Object.hasOwn(fields, name)

const kindOfExtra: Record<UsedField['kind'], Kind> = {
  text: 'text', url: 'text', number: 'number', date: 'day', select: 'option', multi_select: 'options', checkbox: 'tick', person: 'people',
}
/** What is known about a field. Nothing about one that does not exist, or that the project does not use. */
export function factsOf(name: string, project?: ProjectBody): Facts | undefined {
  if (isOwn(name)) return fields[name]
  const extra = isExtra(name) ? extraOf(project, name) : undefined
  return extra && !extra.archived_at ? { kind: kindOfExtra[extra.kind], mayBeEmpty: true } : undefined
}

const empty = ['empty', 'not_empty'] as const
const byKind = {
  choice: ['in', 'not_in'],
  labels: ['any_of', 'all_of', 'none_of'],
  options: ['any_of', 'all_of', 'none_of'],
  day: ['before', 'not_before', 'after', 'on', 'between'],
  moment: ['before', 'not_before', 'after', 'between'],
  number: ['on', 'before', 'after', 'between'],
  text: ['contains'],
  tick: [],
} as const
export type Op = (typeof byKind)[keyof typeof byKind][number] | (typeof empty)[number]

export const opsOf = ({ kind, mayBeEmpty }: Facts): Op[] => [...byKind[kind in byKind ? (kind as keyof typeof byKind) : 'choice'], ...(mayBeEmpty ? empty : [])]
export const isOp = (facts: Facts, op: string): op is Op => (opsOf(facts) as string[]).includes(op)

const hasNoValues = (op: string) => op === 'empty' || op === 'not_empty'
/** How many days or numbers a condition needs. */
export const daysOf = (op: string) => (hasNoValues(op) ? 0 : op === 'between' ? 2 : 1)

/** What somebody gets who adds a condition: most often one asks for what is overdue, or for what is ticked. */
export function newCondition(field: FieldName, facts: Facts): Condition {
  const { kind } = facts
  if (kind === 'tick') return { field, op: 'not_empty' }
  return { field, op: opsOf(facts)[0]!, values: kind === 'day' || kind === 'moment' ? ['today'] : [] }
}

/** The same with another word for how, as far as the values make sense there. */
export function withOp({ field, op, values = [] }: Condition, to: Op, { kind }: Facts): Condition {
  if (hasNoValues(to)) return { field, op: to }
  if (kind === 'number') return { field, op: to, values: values.slice(0, daysOf(to)) }
  if (kind !== 'day' && kind !== 'moment') return { field, op: to, values }
  const [from = 'today', until = from] = hasNoValues(op) ? [] : values
  return { field, op: to, values: [from, until].slice(0, daysOf(to)) }
}

/** One without a value is still being written, and the server is not asked yet. What it does not know at all came with the address. */
export function isComplete({ field, op, values = [] }: Condition, project?: ProjectBody) {
  const facts = factsOf(field, project)
  if (!facts || !isOp(facts, op) || hasNoValues(op)) return true
  return facts.kind === 'number' ? values.filter(v => typeof v === 'number').length === daysOf(op) : values.length > 0
}
