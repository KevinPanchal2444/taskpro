import { useQueryClient } from '@tanstack/react-query'
import type { TaskBody, TaskItem } from '../../api/gen/types'
import { liveOf } from '../../api/live/live'
import { RequestFault } from '../../api/request'

/** What a list holds of a task that was loaded whole. */
export function itemOf(task: TaskBody): TaskItem {
  const item: Partial<TaskBody> = { ...task }
  for (const more of ['description', 'subtasks', 'seq'] as const) delete item[more]
  return item as TaskItem
}

/** What the server has of a task whose fields somebody else has changed meanwhile. */
export const currentOf = (fault: unknown) => (fault instanceof RequestFault && fault.code === 'conflict' ? (fault.current as TaskBody | undefined) : undefined)

/** The last change of each task that is on its way, so that they arrive in their order. */
const onTheirWay = new Map<string, Promise<TaskBody>>()

/**
 * For every change of a task by this person. It shows at once, and goes to the server after the earlier ones of this task.
 * `send` gets the version from which the change begins. If the server refuses it, the task is shown as before, and the
 * caller says why. Gives back nothing if the task has been changed again meanwhile, because that shows already.
 */
export function useOwn(workspace: string) {
  const client = useQueryClient()
  return async function own(task: TaskItem, changes: Partial<TaskItem>, send: (version: number) => Promise<TaskBody>) {
    const { id } = task
    const live = liveOf(client, workspace)
    const fields = Object.keys(changes)
    live.show({ ...task, ...changes }, fields)
    const earlier = onTheirWay.get(id)
    const sent = Promise.resolve(earlier?.catch(() => undefined)).then(before => send(before?.version ?? task.version))
    onTheirWay.set(id, sent)
    try {
      const now = await sent
      if (onTheirWay.get(id) !== sent) return undefined
      live.show(itemOf(now), fields, now.seq)
      return now
    } catch (fault) {
      if (onTheirWay.get(id) === sent) {
        const current = currentOf(fault)
        live.show(task, fields)
        if (current) live.show(itemOf(current), fields, current.seq)
        else live.release(id)
      }
      // What was shown can rest on more than this one change, so the server says how it is.
      void client.invalidateQueries({ queryKey: ['workspace', workspace, 'tasks'] })
      throw fault
    } finally {
      if (onTheirWay.get(id) === sent) onTheirWay.delete(id)
    }
  }
}
