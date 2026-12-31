import { useQueries, useQuery } from '@tanstack/react-query'
import type { ReactNode } from 'react'
import { useIntl } from 'react-intl'
import type { Condition, ProjectBody } from '../../api/gen/types'
import { queries } from '../../api/queries'
import { priorities } from '../../ui/Priority'
import { Face, SwatchLabel } from '../../ui/small'
import { StatusBox } from '../../ui/StatusBox'
import { extraOf, isExtra, type Words } from '../tasks'
import { daysOf, factsOf, isOp, isOwn, type FieldName } from './fields'

export type Choice = { value: string | number; name: string; look?: ReactNode }
const byName = <T extends { name: string }>(all: T[]) => all.toSorted((a, b) => a.name.localeCompare(b.name))
export const categories = ['backlog', 'todo', 'in_progress', 'done', 'cancelled'] as const

/** What stands for the values of conditions, in words. */
export function useWording(workspace: string, project: ProjectBody | undefined, words: Words, filter: Condition[]) {
  const { formatMessage, formatDate, formatList, formatNumber } = useIntl()
  const parents = [...new Set(filter.flatMap(c => (c.field === 'parent' ? ((c.values ?? []) as string[]) : [])))]
  const parentTasks = useQueries({ queries: parents.map(id => queries.task(workspace, id)) })
  const tasks = parentTasks.flatMap(({ data }) => data ?? [])
  const chosen = filter.flatMap(c => (c.field === 'project' ? ((c.values ?? []) as string[]) : []))
  const active = useQuery({ ...queries.projects(workspace), enabled: chosen.length > 0 || !project })
  // One that is archived has a name too, but is not offered.
  const isAnyAway = !!active.data && chosen.some(id => !active.data.some(p => p.id === id))
  const archived = useQuery({ ...queries.projectsPutAway(workspace, 'archived'), enabled: isAnyAway })
  const projects = [...(active.data ?? []), ...(archived.data ?? []).filter(p => chosen.includes(p.id))]
  const isLoading = active.isLoading || archived.isLoading || parentTasks.some(t => t.isLoading)

  /** What one can choose; nothing where one writes. */
  function choicesOf(field: FieldName): Choice[] {
    switch (factsOf(field, project)?.kind) {
      case 'project':
        return byName(projects).map(p => ({ value: p.id, name: p.name }))
      case 'status':
        return (project?.statuses ?? []).map(s => ({ value: s.id, name: s.name, look: <StatusBox category={s.category} colour={s.color} /> }))
      case 'category':
        return categories.map(value => ({ value, name: formatMessage({ id: `category.${value}` }) }))
      case 'type':
        return [...words.types.values()].map(t => ({ value: t.id, name: t.name, look: <SwatchLabel name="" colour={t.color} icon={t.icon} /> }))
      case 'priority':
        return priorities.map((p, value) => ({ value, name: formatMessage({ id: `priority.${p}` }) })).toReversed()
      case 'labels':
        return [...words.labels.values()].map(l => ({ value: l.id, name: l.name, look: <SwatchLabel name="" colour={l.color} /> }))
      case 'people':
        return [
          { value: 'me', name: formatMessage({ id: 'filter.me' }) },
          ...[...words.people.values()].toSorted((a, b) => Number(b.active) - Number(a.active) || a.name.localeCompare(b.name)).map(p => ({ value: p.id, name: p.name, look: <Face name={p.name} picture={p.picture} /> })),
        ]
      case 'option':
      case 'options':
        return extraOf(project, field)!.options.map(o => ({ value: o.id, name: o.name, look: <SwatchLabel name="" colour={o.color} /> }))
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

  const nameOf = (field: string) => (isOwn(field) ? formatMessage({ id: `filter.field.${field}` }) : (extraOf(project, field)?.name ?? (isExtra(field) ? '?' : field || '?')))
  /** How an operator is called. Days are before and after each other, and numbers less and more. */
  const opName = (field: string, op: string) => {
    const kind = factsOf(field, project)?.kind
    return formatMessage({ id: `filter.${kind === 'number' && daysOf(op) ? 'number' : kind === 'tick' ? 'tick' : 'op'}.${op}` as 'filter.op.in' })
  }

  /** The whole condition, such as "Assignee: Ann Lee or me". */
  function textOf({ field, op, values = [] }: Condition) {
    const name = nameOf(field)
    const facts = factsOf(field, project)
    if (!facts || !isOp(facts, op)) return name
    const { kind } = facts
    if (kind === 'tick' || (kind === 'number' && !daysOf(op))) return kind === 'tick' ? `${name}: ${opName(field, op)}` : formatMessage({ id: `filter.says.${op}` }, { field: name })
    if (kind === 'number') {
      const [from, until] = [0, 1].map(at => (typeof values[at] === 'number' ? formatNumber(values[at], { maximumFractionDigits: 15 }) : '…'))
      return op === 'between' ? formatMessage({ id: 'filter.says.between' }, { field: name, values: from, until }) : `${name} ${opName(field, op)} ${from}`
    }
    if (kind === 'day' || kind === 'moment') return formatMessage({ id: `filter.says.${op}` }, { field: name, values: dayOf(values[0]), until: dayOf(values[1]) })
    if (kind === 'text') return formatMessage({ id: 'filter.says.contains' }, { field: name, values: String(values[0] ?? '') })
    const choices = choicesOf(field as FieldName)
    const all = values.map(v => choices.find(c => c.value === v)?.name ?? '?')
    return formatMessage({ id: `filter.says.${op}` }, { field: name, values: formatList(all, { type: op === 'all_of' ? 'conjunction' : 'disjunction' }) })
  }
  /** Whether it names something that was deleted, or that this person cannot see. */
  const isBroken = ({ field, values = [] }: Condition) =>
    !isLoading && !/^(day|moment|text|number|tick|undefined)$/.test(String(factsOf(field, project)?.kind)) && values.some(v => !choicesOf(field as FieldName).some(c => c.value === v))
  return { choicesOf, dayOf, isBroken, nameOf, opName, textOf }
}
export type Wording = ReturnType<typeof useWording>
