import { FormattedMessage, useIntl } from 'react-intl'
import { ask } from '../../api/ask'
import type { ProjectBody, TaskItem, UsedField } from '../../api/gen/types'
import { Reason } from '../../api/Reason'
import { announce, complain, say } from '../../ui/messages'
import { priorities } from '../../ui/Priority'
import { extraOf, extraValue, isExtra, withExtra, type ExtraName } from './extra'
import { isFinished } from './facts'
import { currentOf, useOwn } from './useOwn'
import { itemOf } from './useTask'
import type { Words } from './useWords'

/** The fields that are saved as soon as they are changed. */
export type Field = 'status_id' | 'priority' | 'assignee_id' | 'label_ids' | 'type_id' | 'start_date' | 'due_date' | 'parent_id' | 'title'
/** With the name of an extra field: its value as the server takes it, and null for none. */
export type AnyField = Field | ExtraName
type ValueOf<F> = F extends Field ? TaskItem[F] : unknown
export type Change = <F extends AnyField>(task: TaskItem, field: F, value: ValueOf<F>) => Promise<TaskItem | undefined>

const valueIn = (task: TaskItem, field: AnyField): unknown => (isExtra(field) ? extraValue(task, field) : task[field])

type Of = Pick<ProjectBody, 'statuses' | 'fields'>

/** The value of a field in words, for messages and the history. */
export function useValueText(project: Of, words: Words) {
  const { formatMessage, formatDate, formatList, formatNumber } = useIntl()
  const extraText = ({ kind, options }: UsedField, value: unknown) => {
    const nameOf = (id: unknown) => options.find(o => o.id === id)?.name ?? '?'
    switch (kind) {
      case 'number':
        return formatNumber(value as number, { maximumFractionDigits: 15 })
      case 'date':
        return formatDate(`${value as string}T12:00`, { dateStyle: 'medium' })
      case 'select':
        return nameOf(value)
      case 'multi_select':
        return formatList((value as string[]).map(nameOf))
      case 'checkbox':
        return formatMessage({ id: 'task.extra.yes' })
      case 'person':
        return words.people.get(value as string)?.name ?? '?'
    }
    return value as string
  }
  return (field: AnyField, value: unknown): string => {
    const none = formatMessage({ id: 'task.field.none' })
    if (value === null || value === '' || value === undefined) return none
    const extra = extraOf(project, field)
    if (extra) return extraText(extra, value)
    const of = (all: Map<string, { name: string }>, id = value as string) => all.get(id)?.name ?? '?'
    switch (field) {
      case 'status_id':
        return project.statuses.find(s => s.id === value)?.name ?? '?'
      case 'priority':
        return formatMessage({ id: `priority.${priorities[value as number]!}` })
      case 'assignee_id':
        return of(words.people)
      case 'label_ids':
        return formatList((value as string[]).map(id => of(words.labels, id))) || none
      case 'type_id':
        return of(words.types)
      case 'start_date':
      case 'due_date':
        return formatDate(`${value as string}T12:00`, { dateStyle: 'medium' })
      case 'parent_id':
        return formatMessage({ id: 'task.parent.other' })
      case 'title':
        return value as string
    }
    return '?' // an extra field that the project does not use any more
  }
}

/** How a field is called. One that the project does not use any more has lost its name here. */
export function useFieldName(project: Of) {
  const { formatMessage } = useIntl()
  return (field: AnyField) => (isExtra(field) ? (extraOf(project, field)?.name ?? formatMessage({ id: 'task.extra.gone' })) : formatMessage({ id: `task.field.${field}` }))
}

/**
 * Changes one field: at once on the screen, with "Undo", and back again with the reason if the server refuses. Gives back the
 * task after that, or nothing if it was refused or changed again meanwhile.
 */
export function useChangeTask(workspace: string, project: Of, words: Words): Change {
  const own = useOwn(workspace)
  const { formatMessage } = useIntl()
  const textOf = useValueText(project, words)
  const nameOf = useFieldName(project)

  async function change<F extends AnyField>(task: TaskItem, field: F, value: ValueOf<F>, isUndo = false) {
    const category = project.statuses.find(s => s.id === value)?.category
    const shown: Partial<TaskItem> = isExtra(field) ? { custom: withExtra(task, field, value) } : { [field]: value, ...(field === 'status_id' && { completed_at: isFinished(category) ? (task.completed_at ?? new Date().toISOString()) : null }) }
    const send = (version: number) =>
      ask('PATCH /workspaces/{workspace_id}/tasks/{id}', {
        path: { workspace_id: workspace, id: task.id },
        body: { base_version: version, changes: isExtra(field) ? { custom: { [field.slice(7)]: value } } : field === 'label_ids' ? labelsChanged(task.label_ids, value as string[]) : { [field]: value } },
      })
    const said = (id: 'task.changed' | 'task.changed.meanwhile', of: TaskItem) =>
      formatMessage({ id }, { key: task.key, field: nameOf(field), value: textOf(field, valueIn(of, field)) })
    try {
      const now = await own(task, shown, send)
      if (!now) return undefined
      const text = said('task.changed', now)
      if (isUndo) announce(text)
      else say(text, { name: <FormattedMessage id="action.undo" />, run: () => void change(itemOf(now), field, field === 'label_ids' ? (withoutChange(now.label_ids, task.label_ids, value as string[]) as ValueOf<F>) : (valueIn(task, field) as ValueOf<F>), true) })
      return itemOf(now)
    } catch (fault) {
      const current = currentOf(fault)
      if (current)
        say(said('task.changed.meanwhile', current), {
          name: <FormattedMessage id="task.change.anyway" values={{ value: textOf(field, value) }} />,
          run: () => void change(itemOf(current), field, value, true),
        })
      else complain(<FormattedMessage id="task.not_changed" values={{ key: task.key, reason: <Reason fault={fault} changing /> }} />)
      return undefined
    }
  }
  return (task, field, value) => change(task, field, value)
}

/** What others have put on or taken off meanwhile stays. */
const withoutChange = (now: string[], before: string[], after: string[]) => [...now.filter(l => before.includes(l) || !after.includes(l)), ...before.filter(l => !after.includes(l) && !now.includes(l))]

/** Labels are put on and taken off one by one, so that two people never disturb each other. */
export function labelsChanged(before: string[], after: string[]) {
  const [on, off] = [after.filter(l => !before.includes(l)), before.filter(l => !after.includes(l))]
  return { ...(on.length && { labels_add: on }), ...(off.length && { labels_remove: off }) }
}
