import { useQueryClient } from '@tanstack/react-query'
import { FormattedMessage, useIntl } from 'react-intl'
import { ask } from '../../api/ask'
import type { ProjectBody, TaskBody, TaskItem } from '../../api/gen/types'
import type { Asked } from '../../api/live/lists'
import { liveOf } from '../../api/live/live'
import { queries } from '../../api/queries'
import { Reason } from '../../api/Reason'
import { announce, complain, say } from '../../ui/messages'
import { isFinished } from './facts'
import { rankBetween } from './rank'

/** The column, and the tasks above and below. Without both it goes to the end. */
export type Target = { status: string; above?: TaskItem; below?: TaskItem }

/** What a list holds of a task that was loaded whole. */
export function itemOf(task: TaskBody): TaskItem {
  const item: Partial<TaskBody> = { ...task }
  for (const more of ['description', 'subtasks', 'seq'] as const) delete item[more]
  return item as TaskItem
}

/** The last move of each task that is on its way, so that they arrive in their order. */
const moves = new Map<string, Promise<TaskBody>>()

/** Moves a task on the board: at once on the screen, and back again if the server refuses. */
export function useMove(workspace: string, project: ProjectBody, board: Asked) {
  const client = useQueryClient()
  const { formatMessage } = useIntl()
  const statusOf = (id: string) => project.statuses.find(s => s.id === id)
  const columnOf = (status: string) => client.getQueryData(queries.tasks(workspace, board).queryKey)?.sections.find(s => s.status === status)

  return async function move(task: TaskItem, { status, above, below }: Target, isUndo = false) {
    const { id, key } = task
    const live = liveOf(client, workspace)
    const fields = ['status_id', 'rank']
    const was = columnOf(task.status_id)?.items ?? []
    const at = was.findIndex(t => t.id === id)
    const back: Target = { status: task.status_id, above: was[at - 1], below: was[at + 1] }
    const completed_at = isFinished(statusOf(status)?.category) ? (task.completed_at ?? new Date().toISOString()) : null
    live.show({ ...task, status_id: status, rank: rankBetween(above?.rank, below?.rank), completed_at }, fields)

    const earlier = moves.get(id)
    const own = Promise.resolve(earlier?.catch(() => undefined)).then(() =>
      ask('POST /workspaces/{workspace_id}/tasks/{id}/move', {
        path: { workspace_id: workspace, id },
        body: { status_id: status, ...(above && { after_id: above.id }), ...(below && { before_id: below.id }) },
      }),
    )
    moves.set(id, own)
    try {
      const now = await own
      if (moves.get(id) !== own) return // It has been moved again, and that shows already.
      live.show(itemOf(now), fields, now.seq)
      const column = columnOf(status)
      const place = (column?.items.findIndex(t => t.id === id) ?? -1) + 1
      const name = statusOf(status)?.name
      const text = formatMessage({ id: place ? 'task.moved' : 'task.moved.end' }, { key, name, place, count: column?.total })
      if (isUndo || status === task.status_id) announce(text)
      else say(text, { name: <FormattedMessage id="action.undo" />, run: () => void move(itemOf(now), back, true) })
    } catch (fault) {
      if (moves.get(id) === own) {
        live.show(task, fields)
        live.release(id)
      }
      // What was shown can rest on more than this one move, so the server says how it is.
      void client.invalidateQueries({ queryKey: ['workspace', workspace, 'tasks'] })
      complain(<FormattedMessage id="task.not_moved" values={{ key, reason: <Reason fault={fault} changing /> }} />)
    } finally {
      if (moves.get(id) === own) moves.delete(id)
    }
  }
}
export type Move = ReturnType<typeof useMove>
