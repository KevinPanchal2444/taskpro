import { notifyManager, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { FormattedMessage } from 'react-intl'
import { ask } from '../../api/ask'
import type { PostApiV1WorkspacesByWorkspaceIdTasksBulkRequest as Request, TaskItem } from '../../api/gen/types'
import { liveOf } from '../../api/live/live'
import { Reason } from '../../api/Reason'
import { complain, say } from '../../ui/messages'
import { labelsChanged } from '../tasks'

export type ManyField = 'status_id' | 'assignee_id' | 'priority' | 'label_ids' | 'due_date'
type What = Pick<Request, 'changes' | 'in_bin'>
const mostAtOnce = 200

/** Changes many tasks, 200 with each request, and takes that back. `progress` is there while something is on its way. */
export function useMany(workspace: string) {
  const client = useQueryClient()
  const [progress, setProgress] = useState<{ done: number; count: number }>()

  /** What was changed, also if a later request failed. */
  async function send(tasks: Request['tasks'], what: What, field?: ManyField) {
    const done: TaskItem[] = []
    const live = liveOf(client, workspace)
    try {
      for (let at = 0; at < tasks.length; at += mostAtOnce) {
        setProgress({ done: at, count: tasks.length })
        const { items, seq } = await ask('POST /workspaces/{workspace_id}/tasks/bulk', { path: { workspace_id: workspace }, body: { tasks: tasks.slice(at, at + mostAtOnce), ...what } })
        done.push(...items)
        // At once, because the next change may come before the feed, and taking that one back needs the versions of now.
        if (field) notifyManager.batch(() => items.forEach(t => live.show(t, field === 'status_id' ? [field, 'completed_at'] : [field], seq)))
        live.look()
      }
      return { done }
    } catch (fault) {
      return { done, fault }
    } finally {
      setProgress(undefined)
    }
  }
  const refused = (count: number, fault: unknown) => complain(<FormattedMessage id="many.not_changed" values={{ count, reason: <Reason fault={fault} changing /> }} />)

  /** Gives each task its old value: one request for each of them. Those that somebody else has changed since stay as they are. */
  async function back(now: TaskItem[], before: Map<string, TaskItem>, field: ManyField) {
    const groups = new Map<string, { changes: Request['changes']; tasks: Request['tasks'] }>()
    for (const { id, version, label_ids } of now) {
      const old = before.get(id)!
      if (old.version !== version - 1) continue // the page did not know its old value
      const changes = field === 'label_ids' ? labelsChanged(label_ids, old.label_ids) : { [field]: old[field] }
      const key = JSON.stringify(changes)
      groups.set(key, { changes, tasks: [...(groups.get(key)?.tasks ?? []), { id, version }] })
    }
    let count = 0
    for (const { changes, tasks } of groups.values()) {
      const { done, fault } = await send(tasks, { changes }, field)
      count += done.length
      if (fault) return refused(now.length - count, fault)
    }
    say(<FormattedMessage id="many.back" values={{ count, left: now.length - count }} />)
  }

  async function change(tasks: TaskItem[], field: ManyField, changes: Request['changes']) {
    const before = new Map(tasks.map(t => [t.id, t]))
    const { done, fault } = await send(tasks.map(({ id }) => ({ id })), { changes }, field)
    if (fault) refused(tasks.length - done.length, fault)
    if (done.length) say(<FormattedMessage id="many.changed" values={{ count: done.length }} />, { name: <FormattedMessage id="action.undo" />, run: () => void back(done, before, field) })
    else if (!fault) say(<FormattedMessage id="many.unchanged" />)
  }

  async function remove(tasks: TaskItem[]) {
    const { done, fault } = await send(tasks.map(({ id }) => ({ id })), { in_bin: true })
    const restore = async () => {
      const again = await send(done.map(({ id }) => ({ id })), { in_bin: false })
      if (again.fault) refused(done.length - again.done.length, again.fault)
      else say(<FormattedMessage id="many.back" values={{ count: again.done.length, left: 0 }} />)
    }
    if (fault) refused(tasks.length - done.length, fault)
    if (done.length) say(<FormattedMessage id="many.deleted" values={{ count: done.length }} />, { name: <FormattedMessage id="action.undo" />, run: () => void restore() })
  }
  return { progress, change, remove }
}
