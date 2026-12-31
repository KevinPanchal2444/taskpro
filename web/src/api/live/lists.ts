import { ask } from '../ask'
import type { Condition, Sort, TaskItem } from '../gen/types'
import { matches, order, type Around } from './filter'

/** What a page shows: a list in some order, or the board of one project with its statuses side by side. */
export type Asked = { filter?: Condition[]; sort?: Sort[]; board?: string; counts?: boolean }

/** A list, or a column of a board, as far as it is loaded. */
export type Section = {
  status?: string
  items: TaskItem[]
  /** Where the next page begins; null: these are all. */
  next: string | null
  /** The last task when the last page was loaded. What comes after it belongs to the next page, also when this one has moved. */
  end?: TaskItem
  /** Of all that match. In a list 1001 means: more than 1000. */
  total?: number
}
export type Tasks = {
  sections: Section[]
  /** Everything up to this event is in it. */
  seq: number
  /** Where a later page was read. Up to there it can hold what the total does not count, and the other way round. */
  until: number
}

const pageSize = 100
const everyPage = 200

export const conditions = ({ board, filter = [] }: Asked): Condition[] => (board ? [{ field: 'project', op: 'in', values: [board] }, ...filter] : filter)

const wholeSection = (items: TaskItem[], next: string | null, more: Partial<Section> = {}): Section => ({ items, next, end: items.at(-1), ...more })

export async function loadPage(workspace: string, asked: Asked, { status, next }: Pick<Section, 'status' | 'next'>, limit = pageSize, signal?: AbortSignal) {
  const filter = [...conditions(asked), ...(status ? [{ field: 'status', op: 'in', values: [status] }] : [])]
  const count = asked.counts && !status && !next
  return ask('POST /workspaces/{workspace_id}/tasks/query', {
    signal,
    path: { workspace_id: workspace },
    body: { filter, limit, ...(asked.sort && { sort: asked.sort }), ...(next && { cursor: next }), ...(count && { count }) },
  })
}

/** A page that was loaded later. A task that is there already has come through a change, or moved while the page was on its way. */
export function append(section: Section, items: TaskItem[], next: string | null): Section {
  const later = new Map(items.map(t => [t.id, t]))
  const kept = section.items.filter(t => {
    const other = later.get(t.id)
    if (!other || other.version > t.version) return !other
    later.delete(t.id)
    return true
  })
  return { ...section, items: [...kept, ...later.values()], next, end: items.at(-1) ?? section.end }
}

/** Loads a list anew, with as many tasks as were there `before`, so that nobody is thrown back to its beginning. */
export async function loadTasks(workspace: string, asked: Asked, before?: Tasks, signal?: AbortSignal): Promise<Tasks> {
  let seq: number
  let until = 0
  let sections: Section[]
  if (asked.board) {
    const board = await ask('POST /workspaces/{workspace_id}/tasks/board', {
      signal,
      path: { workspace_id: workspace },
      body: { project_id: asked.board, filter: asked.filter ?? [] },
    })
    seq = board.seq
    sections = board.columns.map(c => wholeSection(c.items, c.next_cursor, { status: c.status_id, total: c.total }))
  } else {
    const page = await loadPage(workspace, asked, { next: null }, Math.min(Math.max(before?.sections[0]?.items.length ?? 0, pageSize), everyPage), signal)
    seq = page.seq!
    sections = [wholeSection(page.items, page.next_cursor, { total: page.count })]
  }
  for (const [at, section] of sections.entries()) {
    const wanted = before?.sections.find(s => s.status === section.status)?.items.length ?? 0
    while (sections[at]!.next && sections[at]!.items.length < wanted) {
      const page = await loadPage(workspace, asked, sections[at]!, everyPage, signal)
      seq = Math.min(seq, page.seq!)
      until = Math.max(until, page.seq!)
      sections[at] = append(sections[at]!, page.items, page.next_cursor)
    }
  }
  return { sections, seq, until: until > seq ? until : 0 }
}

/** What is known about why a task is looked at. The total of a list needs it, because it counts tasks that are not loaded. */
export type Hint = {
  /** Numbers of the first and of the newest event about it. */
  first: number
  seq: number
  /** Number of the event with which it came. */
  created?: number
  /** Fields that have changed; undefined: perhaps all. */
  fields?: Set<string>
  /** The total knows of it already. */
  isCounted?: boolean
}

/** Whether a total can be wrong because the parts of the list were read before and after this change. */
export const isBetween = (hint: Hint, data: Tasks, asked: Asked) =>
  hint.seq > data.seq && hint.first <= data.until && !hint.isCounted && data.sections.some(s => s.total !== undefined) && matters(hint, asked)

/** Whether a change can have moved a task into or out of a list. */
function matters({ fields }: Hint, { board, filter = [] }: Asked) {
  const by = (field: string) => filter.some(f => f.field === field)
  if (!fields || (fields.size > 0 && by('updated_at'))) return true
  return [...fields].some(field => {
    const name = field === 'label_ids' ? 'label' : field.replace(/_id$/, '')
    if (name === 'custom') return filter.some(f => f.field.startsWith('custom:')) // one's own change does not say which
    return by(name) || (name === 'status' && (!!board || by('status_category') || by('completed_at'))) || (/^(title|description)$/.test(name) && by('text'))
  })
}

/**
 * Puts a task where it belongs now, or takes it away; null: it is gone. Gives back the same object if nothing changes, and
 * says whether the server must be asked for the rest.
 */
export function place(data: Tasks, asked: Asked, id: string, task: TaskItem | null, around: Around, hint: Hint): [Tasks, boolean] {
  let loaded: TaskItem | undefined
  for (const { items } of data.sections) loaded ??= items.find(t => t.id === id)
  const filter = conditions(asked)
  const fits = task ? matches(filter, task, around) : false
  if (fits === undefined && !loaded) return [data, true]
  const compare = order(filter, asked.sort, around.optionsOf)
  const isNew = hint.created !== undefined && hint.created > data.seq
  let isUnsure = fits === undefined
  const sections = data.sections.map(section => {
    const { items, next, end, total, status } = section
    const at = items.findIndex(t => t.id === id)
    const belongs = !!task && fits !== false && (!status || status === task.status_id)
    // Behind the loaded part, or between two parts that were read one after the other, a task can have been counted
    // without being here.
    const mayBeBehind = at < 0 && (!!next || hint.first <= data.until) && !isNew && !loaded
    if (mayBeBehind && !hint.isCounted && total !== undefined && matters(hint, asked)) isUnsure = true
    const wasCounted = at >= 0 || (mayBeBehind && belongs)
    const change = total === undefined || hint.isCounted || (!status && total > 1000) ? 0 : Number(belongs) - Number(wasCounted)
    const isHere = belongs && (!next || !end || compare(task, end) <= 0)
    if (at < 0 && !isHere && !change) return section
    const others = at < 0 ? items : items.toSpliced(at, 1)
    let [to, behind] = [0, others.length]
    while (isHere && to < behind) {
      const middle = (to + behind) >> 1
      if (compare(others[middle]!, task) < 0) to = middle + 1
      else behind = middle
    }
    return { ...section, items: isHere ? others.toSpliced(to, 0, task) : others, ...(total !== undefined && { total: total + change }) }
  })
  return [sections.some((s, i) => s !== data.sections[i]) ? { ...data, sections } : data, isUnsure]
}
