import { FormattedMessage, useIntl } from 'react-intl'
import { ask } from '../../api/ask'
import type { ProjectBody, TaskItem } from '../../api/gen/types'
import { Reason } from '../../api/Reason'
import { announce, complain, say } from '../../ui/messages'
import { priorities } from '../../ui/Priority'
import { isFinished } from './facts'
import { currentOf, useOwn } from './useOwn'
import { itemOf } from './useTask'
import type { Words } from './useWords'

/** The fields that are saved as soon as they are changed. */
export type Field = 'status_id' | 'priority' | 'assignee_id' | 'label_ids' | 'type_id' | 'start_date' | 'due_date' | 'parent_id' | 'title'
export type Change = <F extends Field>(task: TaskItem, field: F, value: TaskItem[F]) => Promise<TaskItem | undefined>

type Statuses = Pick<ProjectBody, 'statuses'>

/** The value of a field in words, for messages and the history. */
export function useValueText(project: Statuses, words: Words) {
  const { formatMessage, formatDate, formatList } = useIntl()
  return (field: Field, value: unknown): string => {
    const none = formatMessage({ id: 'task.field.none' })
    if (value === null || value === '' || value === undefined) return none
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
  }
}

/**
 * Changes one field: at once on the screen, with "Undo", and back again with the reason if the server refuses. Gives back the
 * task after that, or nothing if it was refused or changed again meanwhile.
 */
export function useChangeTask(workspace: string, project: Statuses, words: Words): Change {
  const own = useOwn(workspace)
  const { formatMessage } = useIntl()
  const textOf = useValueText(project, words)

  async function change<F extends Field>(task: TaskItem, field: F, value: TaskItem[F], isUndo = false) {
    const category = project.statuses.find(s => s.id === value)?.category
    const shown: Partial<TaskItem> = { [field]: value, ...(field === 'status_id' && { completed_at: isFinished(category) ? (task.completed_at ?? new Date().toISOString()) : null }) }
    const send = (version: number) =>
      ask('PATCH /workspaces/{workspace_id}/tasks/{id}', {
        path: { workspace_id: workspace, id: task.id },
        body: { base_version: version, changes: field === 'label_ids' ? labelsChanged(task.label_ids, value as string[]) : { [field]: value } },
      })
    const said = (id: 'task.changed' | 'task.changed.meanwhile', of: TaskItem) =>
      formatMessage({ id }, { key: task.key, field: formatMessage({ id: `task.field.${field}` }), value: textOf(field, of[field]) })
    try {
      const now = await own(task, shown, send)
      if (!now) return undefined
      const text = said('task.changed', now)
      if (isUndo) announce(text)
      else say(text, { name: <FormattedMessage id="action.undo" />, run: () => void change(itemOf(now), field, field === 'label_ids' ? (withoutChange(now.label_ids, task.label_ids, value as string[]) as TaskItem[F]) : task[field], true) })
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
function labelsChanged(before: string[], after: string[]) {
  const [on, off] = [after.filter(l => !before.includes(l)), before.filter(l => !after.includes(l))]
  return { ...(on.length && { labels_add: on }), ...(off.length && { labels_remove: off }) }
}
