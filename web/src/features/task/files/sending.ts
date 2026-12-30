import { ask } from '../../../api/ask'
import { isGone, RequestFault } from '../../../api/request'
import { uploads, type Target, type Upload } from './store'

/** The server takes three contents at once from one person, and pictures want to be loaded meanwhile. */
const together = 2

const come = new Map<string, number>()

const change = (id: string, to: Partial<Upload>) => uploads.set(all => all.map(u => (u.id === id ? { ...u, ...to } : u)))
const find = (id: string) => uploads.get().find(u => u.id === id)
const take = (which: (u: Upload) => boolean) => uploads.set(all => all.filter(u => !which(u)))

export function upload(to: Target, files: File[]) {
  const isTooLarge = (file: File) => file.size > to.most
  uploads.set(all => [
    ...all,
    ...files.map(file => ({
      ...to,
      id: crypto.randomUUID(),
      file,
      part: 0,
      state: isTooLarge(file) ? ('failed' as const) : ('waiting' as const),
      fault: isTooLarge(file) ? new RequestFault('too_large') : undefined,
    })),
  ])
  next()
}

export function retry(id: string) {
  change(id, { state: 'waiting', fault: undefined })
  next()
}

function next() {
  const all = uploads.get()
  const free = together - all.filter(u => u.state === 'running').length
  for (const u of all.filter(u => u.state === 'waiting').slice(0, Math.max(0, free))) void run(u)
}

async function run({ id, file, sent, place, workspace, project, task, onCome, onEnd }: Upload) {
  const end = new AbortController()
  const { signal } = end
  change(id, { state: 'running', part: 0, end })
  const path = { workspace_id: workspace }
  try {
    // Otherwise a file that was moved meanwhile would look as if the server did not answer.
    await file.slice(0, 1).arrayBuffer().catch(() => {
      throw new RequestFault('not_readable')
    })
    const wasSent = !!sent
    sent ??= await ask('POST /workspaces/{workspace_id}/files', { path, query: { project_id: project }, body: file, signal, onProgress: part => change(id, { part }) })
    const { id: file_id } = sent
    change(id, { sent, part: 1 })
    if (task) {
      const [here, attach] = [{ ...path, id: task }, { file_ids: [file_id] }]
      await ask('POST /workspaces/{workspace_id}/tasks/{id}/files', { path: here, body: attach, signal }).catch(async (fault: unknown) => {
        // The try before did attach it, only the answer was lost.
        if (!wasSent || !isGone(fault) || !(await ask('GET /workspaces/{workspace_id}/tasks/{id}', { path: here, signal })).files.some(f => f.id === file_id)) throw fault
      })
    }
    if (!find(id)) return // it was cancelled at the last moment
    take(u => u.id === id)
    onCome(sent)
    come.set(place, (come.get(place) ?? 0) + 1)
  } catch (fault) {
    change(id, { state: 'failed', fault })
  } finally {
    if (come.has(place) && !uploads.get().some(u => u.place === place && u.state !== 'failed')) {
      onEnd(come.get(place)!)
      come.delete(place)
    }
    next()
  }
}
