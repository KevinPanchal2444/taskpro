import { useQueryClient } from '@tanstack/react-query'
import { FormattedMessage, useIntl } from 'react-intl'
import { ask } from '../../api/ask'
import type { ProjectBody, TaskItem } from '../../api/gen/types'
import type { Asked } from '../../api/live/lists'
import { queries } from '../../api/queries'
import { Reason } from '../../api/Reason'
import { announce, complain, say } from '../../ui/messages'
import { isFinished } from './facts'
import { rankBetween } from './rank'
import { useOwn } from './useOwn'
import { itemOf } from './useTask'

/** The column, and the tasks above and below. Without both it goes to the end. */
export type Target = { status: string; above?: TaskItem; below?: TaskItem }

/** Moves a task on the board: at once on the screen, and back again if the server refuses. */
export function useMove(workspace: string, project: ProjectBody, board: Asked) {
  const client = useQueryClient()
  const own = useOwn(workspace)
  const { formatMessage } = useIntl()
  const statusOf = (id: string) => project.statuses.find(s => s.id === id)
  const columnOf = (status: string) => client.getQueryData(queries.tasks(workspace, board).queryKey)?.sections.find(s => s.status === status)

  return async function move(task: TaskItem, { status, above, below }: Target, isUndo = false) {
    const { id, key } = task
    const was = columnOf(task.status_id)?.items ?? []
    const at = was.findIndex(t => t.id === id)
    const back: Target = { status: task.status_id, above: was[at - 1], below: was[at + 1] }
    const completed_at = isFinished(statusOf(status)?.category) ? (task.completed_at ?? new Date().toISOString()) : null
    const send = () =>
      ask('POST /workspaces/{workspace_id}/tasks/{id}/move', {
        path: { workspace_id: workspace, id },
        body: { status_id: status, ...(above && { after_id: above.id }), ...(below && { before_id: below.id }) },
      })
    try {
      const now = await own(task, { status_id: status, rank: rankBetween(above?.rank, below?.rank), completed_at }, send)
      if (!now) return
      const column = columnOf(status)
      const place = (column?.items.findIndex(t => t.id === id) ?? -1) + 1
      const name = statusOf(status)?.name
      const text = formatMessage({ id: place ? 'task.moved' : 'task.moved.end' }, { key, name, place, count: column?.total })
      if (isUndo || status === task.status_id) announce(text)
      else say(text, { name: <FormattedMessage id="action.undo" />, run: () => void move(itemOf(now), back, true) })
    } catch (fault) {
      complain(<FormattedMessage id="task.not_moved" values={{ key, reason: <Reason fault={fault} changing /> }} />)
    }
  }
}
export type Move = ReturnType<typeof useMove>
