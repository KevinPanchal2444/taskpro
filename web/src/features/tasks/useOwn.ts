import { useQueryClient } from '@tanstack/react-query'
import type { TaskBody, TaskItem } from '../../api/gen/types'
import { liveOf } from '../../api/live/live'
import { RequestFault } from '../../api/request'
import { itemOf, keepTask, underWay } from './useTask'

/** What the server has of a task whose fields somebody else has changed meanwhile. */
export const currentOf = (fault: unknown) => (fault instanceof RequestFault && fault.code === 'conflict' ? (fault.current as TaskBody | undefined) : undefined)

/**
 * The last change of each task, so that they arrive in their order. It stays after its answer, because the next one can come
 * before that is drawn. Beginning from the version on the screen, it would lose against this person's own change.
 */
const last = new Map<string, Promise<TaskBody>>()

/**
 * The answer to the change before can hold what others did, which this person has not seen. With its version the server would
 * not notice that this change writes over it.
 */
const isAsSeen = (before: TaskBody, seen: TaskItem, changes: Partial<TaskItem>) =>
  (Object.keys(changes) as (keyof TaskItem)[]).every(field => field === 'completed_at' || JSON.stringify(before[field]) === JSON.stringify(seen[field]))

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
    underWay.set(all => new Map(all).set(id, { ...all.get(id), ...changes }))
    const earlier = last.get(id)
    const sent = Promise.resolve(earlier?.catch(() => undefined)).then(before => send(before && before.version > task.version && isAsSeen(before, task, changes) ? before.version : task.version))
    last.set(id, sent)
    try {
      const now = await sent
      if (last.get(id) !== sent) return undefined
      live.show(itemOf(now), fields, now.seq)
      keepTask(client, workspace, now)
      return now
    } catch (fault) {
      if (last.get(id) === sent) {
        const current = currentOf(fault)
        live.show(task, fields)
        if (current) {
          live.show(itemOf(current), fields, current.seq)
          keepTask(client, workspace, current)
        } else live.release(id)
      }
      // What was shown can rest on more than this one change, so the server says how it is.
      for (const kind of ['tasks', 'task']) void client.invalidateQueries({ queryKey: ['workspace', workspace, kind] })
      throw fault
    } finally {
      if (last.get(id) === sent) underWay.set(all => new Map([...all].filter(([other]) => other !== id)))
    }
  }
}
