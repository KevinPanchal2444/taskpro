import type { FileItem } from '../../../api/gen/types'
import { createStore } from '../../../ui/store'

/** Where a file goes. With `task` it belongs to the task as soon as it has arrived; without, it waits for the comment that takes it. */
export type Target = { place: string; workspace: string; project: string; task?: string; most: number; onCome: (file: FileItem) => void; onEnd: (count: number) => void }
export type Upload = Target & {
  id: string
  file: File
  /** From 0 to 1. */
  part: number
  state: 'waiting' | 'running' | 'failed'
  fault?: unknown
  end?: AbortController
  /** It is on the server, but perhaps not a part of the task yet. */
  sent?: FileItem
}

/** Not a part of a page, so that files go on when somebody looks at another task. sending.ts does what is to be done with them. */
export const uploads = createStore<Upload[]>([])

/** Ends some, or takes the lines of those that have failed away. */
export function cancel(which: (u: Upload) => boolean) {
  const all = uploads.get().filter(which)
  if (!all.length) return
  uploads.set(old => old.filter(u => !all.includes(u)))
  for (const { end } of all) end?.abort() // which begins the next one
}
