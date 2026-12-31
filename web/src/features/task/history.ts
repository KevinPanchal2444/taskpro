import type { Event } from '../../api/gen/types'

/** One line of the history. Of several quick changes only what came out of them counts. */
export type Entry = {
  seq: number
  at: string
  who: string | null
  kind: 'created' | 'deleted' | 'restored' | 'comment_deleted' | 'changed' | 'linked' | 'unlinked' | 'moved'
  /** For each field what it had before and what it has now. */
  changes: Record<string, [old: unknown, now: unknown]>
  isTextChanged: boolean
  /** What it has to do with another task, as this one sees it, or how it was called in another project. */
  link?: { kind?: string; key: string; now?: string }
}

const together = 5 * 60_000
const kinds: Record<string, Entry['kind']> = {
  'task.created': 'created',
  'task.deleted': 'deleted',
  'task.restored': 'restored',
  'task.updated': 'changed',
  'comment.deleted': 'comment_deleted',
  'task.linked': 'linked',
  'task.unlinked': 'unlinked',
  'task.moved_in': 'moved',
}
const isSame = (a: unknown, b: unknown) => JSON.stringify(a) === JSON.stringify(b)

/** The events of a task as entries. Changes by the same person within five minutes are one, unless something else came between. */
export function entriesOf(events: Event[]): Entry[] {
  const entries: Entry[] = []
  let last: Entry | undefined
  for (const { seq, at, kind: name, actor_id: who, data } of events) {
    const kind = kinds[name]
    const told = (data ?? {}) as { changes?: Entry['changes']; description_changed?: boolean; kind?: string; other_key?: string; old_key?: string; new_key?: string }
    // Its place on the board says nothing that one would want to read later.
    const changes = Object.entries(kind === 'changed' ? (told.changes ?? {}) : {}).filter(([field]) => field !== 'rank')
    if (kind === 'changed' && !changes.length && !told.description_changed) continue
    if (kind === 'changed' && last?.kind === 'changed' && last.who === who && Date.parse(at) - Date.parse(last.at) <= together) {
      for (const [field, [old, now]] of changes) last.changes[field] = [last.changes[field] ? last.changes[field][0] : old, now]
      last.isTextChanged ||= !!told.description_changed
      Object.assign(last, { at, seq })
      continue
    }
    last = kind && { seq, at, who, kind, changes: Object.fromEntries(changes), isTextChanged: !!told.description_changed, ...(told.other_key && { link: { kind: told.kind, key: told.other_key } }), ...(told.old_key && { link: { key: told.old_key, now: told.new_key } }) }
    if (last) entries.push(last)
  }
  for (const entry of entries) entry.changes = Object.fromEntries(Object.entries(entry.changes).filter(([, [old, now]]) => !isSame(old, now)))
  return entries.filter(e => e.kind !== 'changed' || e.isTextChanged || Object.keys(e.changes).length > 0)
}

/** Whoever changed this field last. `description` is one too. */
export const whoChanged = (events: Event[], field: string) =>
  events.findLast(({ data }) => {
    const { changes = {}, description_changed } = (data ?? {}) as { changes?: object; description_changed?: boolean }
    return field in changes || (field === 'description' && description_changed)
  })
