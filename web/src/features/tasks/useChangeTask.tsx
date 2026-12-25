import { FormattedMessage, useIntl } from 'react-intl'
import { ask } from '../../api/ask'
import type { ProjectBody, TaskItem } from '../../api/gen/types'
import { Reason } from '../../api/Reason'
import { announce, complain, say } from '../../ui/messages'
import { priorities } from '../../ui/Priority'
import { isFinished } from './facts'
import { currentOf, itemOf, useOwn } from './useOwn'
import type { Words } from './useWords'

/** The fields that are saved as soon as they are changed. */
export type Field = 'status_id' | 'priority' | 'assignee_id' | 'label_ids' | 'type_id' | 'start_date' | 'due_date' | 'parent_id' | 'title'
export type Change = <F extends Field>(task: TaskItem, field: F, value: TaskItem[F]) => Promise<void>

/** A field of a task in words, for messages. */
export function useValueText(project: ProjectBody, words: Words) {
  const { formatMessage, formatDate, formatList } = useIntl()
  return (task: TaskItem, field: Field): string => {
    const nameOf = (all: Map<string, { name: string }>, id: string) => all.get(id)?.name ?? '?'
    const text = {
      status_id: () => project.statuses.find(s => s.id === task.status_id)?.name,
      priority: () => formatMessage({ id: `priority.${priorities[task.priority]!}` }),
      assignee_id: () => task.assignee_id && nameOf(words.people, task.assignee_id),
      label_ids: () => formatList(task.label_ids.map(id => nameOf(words.labels, id))),
      type_id: () => nameOf(words.types, task.type_id),
      start_date: () => task.start_date && formatDate(`${task.start_date}T12:00`, { dateStyle: 'medium' }),
      due_date: () => task.due_date && formatDate(`${task.due_date}T12:00`, { dateStyle: 'medium' }),
      parent_id: () => task.parent_id && formatMessage({ id: 'task.parent.other' }),
      title: () => task.title,
    }[field]()
    return text || formatMessage({ id: 'task.field.none' })
  }
}

/** Changes one field: at once on the screen, with "Undo", and back again with the reason if the server refuses. */
export function useChangeTask(workspace: string, project: ProjectBody, words: Words): Change {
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
      formatMessage({ id }, { key: task.key, field: formatMessage({ id: `task.field.${field}` }), value: textOf(of, field) })
    try {
      const now = await own(task, shown, send)
      if (!now) return
      const text = said('task.changed', now)
      if (isUndo) announce(text)
      else say(text, { name: <FormattedMessage id="action.undo" />, run: () => void change(itemOf(now), field, task[field], true) })
    } catch (fault) {
      const current = currentOf(fault)
      if (current)
        say(said('task.changed.meanwhile', current), {
          name: <FormattedMessage id="task.change.anyway" values={{ value: textOf({ ...task, ...shown }, field) }} />,
          run: () => void change(itemOf(current), field, value, true),
        })
      else complain(<FormattedMessage id="task.not_changed" values={{ key: task.key, reason: <Reason fault={fault} changing /> }} />)
    }
  }
  return (task, field, value) => change(task, field, value)
}

/** Labels are put on and taken off one by one, so that two people never disturb each other. */
function labelsChanged(before: string[], after: string[]) {
  const [on, off] = [after.filter(l => !before.includes(l)), before.filter(l => !after.includes(l))]
  return { ...(on.length && { labels_add: on }), ...(off.length && { labels_remove: off }) }
}
