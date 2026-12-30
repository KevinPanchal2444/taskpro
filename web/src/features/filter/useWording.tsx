import { useQueries } from '@tanstack/react-query'
import type { ReactNode } from 'react'
import { useIntl } from 'react-intl'
import type { Condition, ProjectBody } from '../../api/gen/types'
import { queries } from '../../api/queries'
import { priorities } from '../../ui/Priority'
import { Face, SwatchLabel } from '../../ui/small'
import { StatusBox } from '../../ui/StatusBox'
import type { Words } from '../tasks'
import { fields, isField, isOp, type FieldName } from './fields'

export type Choice = { value: string | number; name: string; look?: ReactNode }
export const categories = ['backlog', 'todo', 'in_progress', 'done', 'cancelled'] as const

/** What stands for the values of conditions, in words. */
export function useWording(workspace: string, project: ProjectBody, words: Words, filter: Condition[]) {
  const { formatMessage, formatDate, formatList } = useIntl()
  const parents = [...new Set(filter.flatMap(c => (c.field === 'parent' ? ((c.values ?? []) as string[]) : [])))]
  const tasks = useQueries({ queries: parents.map(id => queries.task(workspace, id)) }).flatMap(({ data }) => data ?? [])

  /** What one can choose; nothing where one writes. */
  function choicesOf(field: FieldName): Choice[] {
    switch (fields[field].kind) {
      case 'status':
        return project.statuses.map(s => ({ value: s.id, name: s.name, look: <StatusBox category={s.category} colour={s.color} /> }))
      case 'category':
        return categories.map(value => ({ value, name: formatMessage({ id: `category.${value}` }) }))
      case 'type':
        return [...words.types.values()].map(t => ({ value: t.id, name: t.name, look: <SwatchLabel name="" colour={t.color} /> }))
      case 'priority':
        return priorities.map((p, value) => ({ value, name: formatMessage({ id: `priority.${p}` }) })).toReversed()
      case 'labels':
        return [...words.labels.values()].map(l => ({ value: l.id, name: l.name, look: <SwatchLabel name="" colour={l.color} /> }))
      case 'people':
        return [
          { value: 'me', name: formatMessage({ id: 'filter.me' }) },
          ...[...words.people.values()].toSorted((a, b) => Number(b.active) - Number(a.active) || a.name.localeCompare(b.name)).map(p => ({ value: p.id, name: p.name, look: <Face name={p.name} picture={p.picture} /> })),
        ]
      case 'task':
        return tasks.map(t => ({ value: t.id, name: `${t.key} ${t.title}` }))
    }
    return []
  }

  /** Such as "today", "7 days ago" or "1 Mar 2027". */
  function dayOf(value: unknown) {
    const text = String(value)
    if (text === 'week_start' || text === 'month_start') return formatMessage({ id: `filter.day.${text}` })
    const relative = /^today(?:([+-])(\d{1,4}))?$/.exec(text)
    const days = Number(relative?.[2] ?? 0)
    if (relative) return formatMessage({ id: !days ? 'filter.day.today' : relative[1] === '-' ? 'filter.day.ago' : 'filter.day.in' }, { days })
    const date = new Date(`${text}T12:00`)
    return Number.isNaN(date.getTime()) ? text : formatDate(date, { dateStyle: 'medium' })
  }

  const nameOf = (field: string) => (isField(field) ? formatMessage({ id: `filter.field.${field}` }) : field || '?')

  /** The whole condition, such as "Assignee: Ann Lee or me". */
  function textOf({ field, op, values = [] }: Condition) {
    const name = nameOf(field)
    if (!isField(field) || !isOp(field, op)) return name
    const { kind } = fields[field]
    if (kind === 'day' || kind === 'moment') return formatMessage({ id: `filter.says.${op}` }, { field: name, values: dayOf(values[0]), until: dayOf(values[1]) })
    if (kind === 'text') return formatMessage({ id: 'filter.says.contains' }, { field: name, values: String(values[0] ?? '') })
    const choices = choicesOf(field)
    const all = values.map(v => choices.find(c => c.value === v)?.name ?? '?')
    return formatMessage({ id: `filter.says.${op}` }, { field: name, values: formatList(all, { type: op === 'all_of' ? 'conjunction' : 'disjunction' }) })
  }
  return { choicesOf, dayOf, nameOf, textOf }
}
export type Wording = ReturnType<typeof useWording>
