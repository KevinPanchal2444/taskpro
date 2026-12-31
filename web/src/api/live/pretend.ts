import type { Condition, Event, ProfileBody, Sort, StatusItem, TaskItem } from '../gen/types'
import { matches, order, type Around } from './filter'

type Status = { id: string; category: StatusItem['category'] }
type Project = { id: string; key: string; isArchived: boolean; statuses: Status[]; numbers: number }

/** A small server for tests of the live changes: it keeps tasks and events, and answers what the store asks. */
export class PretendServer {
  readonly me = { id: 'me', timezone: 'UTC' } as ProfileBody
  projects: Project[] = []
  tasks = new Map<string, TaskItem>()
  events: Event[] = []
  epoch = 'first'
  mostBehind = 2_000
  /** The questions that were answered, such as "tasks/read". */
  readonly asked: string[] = []
  /** The tasks that were asked for by their ids. */
  readonly read: string[] = []
  readonly #streams = new Set<ReadableStreamDefaultController<Uint8Array>>()

  get seq() {
    return this.events.length
  }

  tell(kind: string, more: Partial<Event> = {}) {
    const at = new Date().toISOString()
    this.events.push({ seq: this.seq + 1, kind, at, actor_id: null, person_id: null, project_id: null, subject_id: null, task_id: null, version: null, via: 'web', data: {}, ...more })
    for (const stream of this.#streams) stream.enqueue(new TextEncoder().encode(`data: {"seq": ${this.seq}}\n\n`))
  }

  addProject(id: string, categories: Status['category'][]) {
    this.projects.push({ id, key: id.toUpperCase(), isArchived: false, statuses: categories.map((category, i) => ({ id: `${id}-${i}`, category })), numbers: 0 })
    this.tell('project.created', { project_id: id })
  }

  create(project: string, fields: Partial<TaskItem> = {}) {
    const p = this.projects.find(one => one.id === project)!
    const at = new Date().toISOString()
    const task: TaskItem = {
      id: `${project}${String(++p.numbers).padStart(4, '0')}`, key: `${p.key}-${p.numbers}`, project_id: project, number: p.numbers, title: `Task ${p.numbers}`,
      type_id: 'task', status_id: p.statuses[0]!.id, parent_id: null, priority: 0, assignee_id: null, start_date: null, due_date: null, rank: `m${String(p.numbers).padStart(5, '0')}`,
      label_ids: [], custom: {}, version: 1, created_by: 'me', external_author: null, created_at: at, updated_at: at, completed_at: null, deleted_at: null,
      counts: { comments: 0, files: 0, subtasks: 0, subtasks_done: 0 }, blocked_by: [], blocked: false, ...fields,
    }
    this.tasks.set(task.id, this.#completed(task, at))
    this.tell('task.created', { project_id: project, task_id: task.id, version: 1, data: { parent_id: task.parent_id } })
    return task.id
  }

  #categoryOf = (status: string) => this.projects.flatMap(p => p.statuses).find(s => s.id === status)?.category

  #completed(task: TaskItem, at: string): TaskItem {
    const isDone = /done|cancelled/.test(this.#categoryOf(task.status_id)!)
    return { ...task, completed_at: isDone ? (task.completed_at ?? at) : null }
  }

  change(id: string, fields: Partial<TaskItem>) {
    const task = this.tasks.get(id)!
    const changes = Object.fromEntries(Object.entries(fields).map(([name, value]) => [name, [task[name as keyof TaskItem], value]]))
    const at = new Date().toISOString()
    const now = this.#completed({ ...task, ...fields, version: task.version + 1, updated_at: at }, at)
    this.tasks.set(id, now)
    this.tell('task.updated', { project_id: task.project_id, task_id: id, version: now.version, data: { changes } })
  }

  comment(id: string) {
    const task = this.tasks.get(id)!
    this.tasks.set(id, { ...task, counts: { ...task.counts, comments: task.counts.comments + 1 } })
    this.tell('comment.created', { project_id: task.project_id, task_id: id, subject_id: 'c' })
  }

  delete(id: string, at: string | null = new Date().toISOString()) {
    const task = this.tasks.get(id)!
    const now = { ...task, deleted_at: at, version: task.version + 1 }
    this.tasks.set(id, now)
    this.tell(at ? 'task.deleted' : 'task.restored', { project_id: task.project_id, task_id: id, version: now.version, data: at ? { parent_id: task.parent_id } : {} })
  }

  /** To the end of another project, with everything below it. */
  transfer(id: string, project: string) {
    const p = this.projects.find(one => one.id === project)!
    const { project_id: from, parent_id: parent } = this.tasks.get(id)!
    const all = [id]
    for (const above of all) all.push(...[...this.tasks.values()].filter(t => t.parent_id === above && !all.includes(t.id)).map(t => t.id))
    for (const one of all) {
      const task = this.tasks.get(one)!
      const at = new Date().toISOString()
      const number = ++p.numbers
      const fields = { project_id: project, number, key: `${p.key}-${number}`, rank: `m${String(number).padStart(5, '0')}`, status_id: p.statuses[0]!.id, ...(one === id && { parent_id: null }) }
      const now = this.#completed({ ...task, ...fields, version: task.version + 1, updated_at: at }, at)
      this.tasks.set(one, now)
      const changes = { status_id: [task.status_id, now.status_id], ...(one === id && parent && { parent_id: [parent, null] }) }
      this.tell('task.moved_out', { project_id: from, task_id: one, data: { to_project_id: project, parent_id: one === id ? parent : null } })
      this.tell('task.moved_in', { project_id: project, task_id: one, version: now.version, data: { old_key: task.key, new_key: now.key, changes } })
    }
  }

  /** One task blocks another one, or does not any more. */
  block(id: string, by: string) {
    const task = this.tasks.get(id)!
    const isNew = !task.blocked_by.includes(by)
    this.tasks.set(id, { ...task, blocked_by: isNew ? [...task.blocked_by, by].sort() : task.blocked_by.filter(one => one !== by) })
    for (const [one, other, kind] of [
      [by, id, 'blocks'],
      [id, by, 'blocked_by'],
    ] as const)
      this.tell(isNew ? 'task.linked' : 'task.unlinked', { project_id: this.tasks.get(one)!.project_id, task_id: one, subject_id: 'l', data: { kind, other_task_id: other } })
  }

  /** New tasks and changed ones, with one event for all of them. */
  import(project: string) {
    const { seq } = this
    for (let n = 0; n < 3; n++) this.create(project, { priority: n, assignee_id: n ? 'me' : null })
    for (const { id } of [...this.tasks.values()].filter(t => t.project_id === project && !t.deleted_at).slice(0, 2)) this.change(id, { title: `Imported ${seq}`, priority: seq % 5 })
    this.events.length = seq
    this.tell('tasks.imported', { project_id: project, data: { tasks: 5 } })
  }

  reorder(project: string) {
    const all = [...this.tasks.values()].filter(t => t.project_id === project).sort(order([{ field: 'project', op: 'in', values: [project] }]))
    all.forEach((t, i) => this.tasks.set(t.id, { ...t, rank: `m${String(i).padStart(5, '0')}` }))
    this.tell('project.reordered', { project_id: project })
  }

  archive(project: string, isArchived: boolean) {
    this.projects.find(p => p.id === project)!.isArchived = isArchived
    this.tell(isArchived ? 'project.archived' : 'project.unarchived', { project_id: project })
  }

  recategorise(project: string, at: number, category: Status['category']) {
    const status = this.projects.find(p => p.id === project)!.statuses[at]!
    const was = status.category
    status.category = category
    for (const t of this.tasks.values()) if (t.status_id === status.id) this.tasks.set(t.id, this.#completed(t, new Date().toISOString()))
    this.tell('status.updated', { project_id: project, subject_id: status.id, data: { changes: { category: [was, category] } } })
  }

  /** What stands in a list now, all of it. */
  list(filter: Condition[], sort?: Sort[]) {
    const around: Around = {
      me: 'me',
      timezone: 'UTC',
      now: new Date(),
      categoryOf: this.#categoryOf,
      isArchived: id => this.projects.find(p => p.id === id)!.isArchived,
    }
    const isText = (t: TaskItem) => filter.every(c => c.field !== 'text' || t.title.includes(c.values![0] as string))
    const rest = filter.filter(c => c.field !== 'text')
    return [...this.tasks.values()]
      .filter(t => matches(rest, t, around) && isText(t))
      .map(t => this.shown(t))
      .sort(order(filter, sort))
  }

  shown(task: TaskItem): TaskItem {
    const below = [...this.tasks.values()].filter(t => t.parent_id === task.id && !t.deleted_at)
    const blocked = task.blocked_by.map(id => this.tasks.get(id)!).some(t => !t.deleted_at && !t.completed_at)
    return { ...task, blocked, counts: { ...task.counts, subtasks: below.length, subtasks_done: below.filter(t => t.completed_at).length } }
  }

  #page(all: TaskItem[], limit: number, cursor: string | undefined, filter: Condition[], sort?: Sort[]) {
    const compare = order(filter, sort)
    const behind = cursor ? all.filter(t => compare(t, JSON.parse(cursor) as TaskItem) > 0) : all
    const items = behind.slice(0, limit)
    return { items, next_cursor: behind.length > limit ? JSON.stringify(items.at(-1)) : null }
  }

  /** Answers like the API; a text instead means a fault with this code. */
  answer(address: string, body: Record<string, unknown>): object | string {
    const url = new URL(address, 'http://server')
    const path = url.pathname.replace('/api/v1/workspaces/w', '').slice(1)
    this.asked.push(path)
    const { seq } = this
    if (path === '') return { id: 'w', slug: 'w', permissions: [], seq }
    if (path === 'changes') {
      const since = Number(url.searchParams.get('since'))
      if (since > seq || seq - since > this.mostBehind || (url.searchParams.get('epoch') ?? this.epoch) !== this.epoch) return 'feed_expired'
      const events = this.events.slice(since, since + 50)
      const more = events.length === 50
      return { epoch: this.epoch, events, more, seq: more ? events.at(-1)!.seq : seq }
    }
    if (path === 'projects') return { items: this.projects.filter(p => !p.isArchived).map(p => ({ id: p.id, key: p.key })), next_cursor: null, seq }
    if (path.startsWith('projects/')) return { ...structuredClone(this.projects.find(p => p.id === path.slice(9))!), seq }
    if (path === 'tasks/read') {
      this.read.push(...(body.ids as string[]))
      const items = (body.ids as string[]).flatMap(id => this.tasks.get(id) ?? []).map(t => this.shown(t))
      return { items, seq }
    }
    if (path === 'tasks/query') {
      const [filter, sort] = [body.filter as Condition[], body.sort as Sort[] | undefined]
      const all = this.list(filter, sort)
      return { ...this.#page(all, body.limit as number, body.cursor as string, filter, sort), ...(body.count === true && { count: Math.min(all.length, 1001) }), seq }
    }
    if (path === 'tasks/board') {
      const only = { field: 'project', op: 'in', values: [body.project_id] }
      const columns = this.projects.find(p => p.id === body.project_id)!.statuses.map(s => {
        const all = this.list([only, ...(body.filter as Condition[]), { field: 'status', op: 'in', values: [s.id] }])
        return { status_id: s.id, total: all.length, ...this.#page(all, 50, undefined, [only]) }
      })
      return { columns, seq }
    }
    throw new Error(`nobody answers ${path}`)
  }

  stream(signal: AbortSignal) {
    let own: ReadableStreamDefaultController<Uint8Array>
    const body = new ReadableStream<Uint8Array>({
      start: stream => {
        own = stream
        this.#streams.add(stream)
        stream.enqueue(new TextEncoder().encode(`: open\n\ndata: {"seq": ${this.seq}}\n\n`))
      },
    })
    signal.addEventListener('abort', () => this.#streams.delete(own) && own.error(signal.reason))
    return new Response(body)
  }

  /** As when the server is started again. */
  hangUp() {
    for (const stream of this.#streams) stream.close()
    this.#streams.clear()
  }
}
