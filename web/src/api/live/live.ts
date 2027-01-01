import { notifyManager, onlineManager, type Query, type QueryClient, type QueryKey } from '@tanstack/react-query'
import { ask, listen } from '../ask'
import type { Event, ProjectBody, ProjectItem, TaskBody, TaskItem } from '../gen/types'
import { queries } from '../queries'
import { isGone, RequestFault } from '../request'
import type { Around } from './filter'
import { append, conditions, isBetween, loadPage, place, type Asked, type Hint, type Tasks } from './lists'

/** What an event of a task says about its fields. */
type Changes = Record<string, [unknown, unknown]>
type Data = { changes?: Changes; description_changed?: boolean; parent_id?: string | null }

/** Milliseconds. */
const times = {
  /** So that not everybody asks at the same moment. */
  spread: 250,
  /** At least between two questions for changes, because one person may have many tabs. */
  apart: 1_000,
  /** Without a live connection. */
  poll: 30_000,
  /** At most, the first time and in the end. */
  reconnect: [5_000, 30_000],
  retry: 5_000,
  read: 1_000,
  /** For what only the server can decide, such as a filter with a text. */
  askAgain: 10_000,
  asleep: 5 * 60_000,
}

const mostKept = 2_000
const mostRead = 200

/** Fields that an event carries whole. After any other change the task is fetched. */
const carried = new Set(['title', 'type_id', 'priority', 'assignee_id', 'start_date', 'due_date', 'rank', 'label_ids'])

type TaskQuery = Query<Tasks, Error, Tasks, ['workspace', string, 'tasks', Asked]>

/** For each list what has happened to a task and is not in that list yet. */
type Hints = Map<TaskQuery, Hint>

const pause = (time: number) => new Promise<void>(done => setTimeout(done, time))

/** Keeps everything that is loaded of a workspace as it is on the server. */
export class Live {
  /** Everything up to this event is in what is loaded. */
  #since = Infinity
  #epoch: string | undefined
  /** The events after #from. What arrives late was asked for before some of them, and gets them then. */
  #events: Event[] = []
  #from = Infinity
  /** Up to which event a list has everything. Without an entry it is as the server sent it. */
  readonly #upTo = new WeakMap<Tasks, number>()
  /**
   * The number up to which the server knew everything when it sent this copy of a task. It decides between two copies with
   * the same version, because the manual order and the numbers of comments and subtasks change without a new version.
   */
  readonly #readAt = new WeakMap<TaskItem, number>()
  /**
   * For a project, or null for all, the last event that changed tasks without saying which, such as a new manual order. The
   * lists are loaded again then, and older copies are not used any more.
   */
  readonly #changedAt = new Map<string | null, number>()
  /** Tasks to be fetched, because the events do not say enough, and those that are on their way. */
  readonly #wanted = new Map<string, Hints>()
  #reading = new Map<string, Hints>()
  /** Tasks with a change of this person that is on its way, and what else has happened to them. That waits for the answer. */
  readonly #held = new Map<string, Hints>()
  /** What became stale while it was on its way for the first time. */
  readonly #again = new Set<string>()
  readonly #asking = new Set<string>()
  readonly #askedAt = new Map<string, number>()
  /** Counts how often everything began anew, because what was on its way then counts no more. */
  #life = 0
  #isReading = false
  #isPulling = false
  #pulledAt = -Infinity
  #isBehind = false
  /** How often asking for the changes has failed. */
  #failures = 0
  #isSignedOut = false
  #hearing: ReturnType<typeof setTimeout> | undefined
  #connection: AbortController | undefined

  constructor(
    readonly client: QueryClient,
    readonly id: string,
  ) {}

  /** Runs until what it gives back is called. Started again, it catches up. */
  start() {
    const { client, id } = this
    if (this.#since === Infinity) {
      const loaded = client.getQueryCache().findAll({ queryKey: ['workspace', id] })
      this.#since = this.#from = Math.min(...loaded.map(q => (q.state.data as { seq?: number } | undefined)?.seq ?? Infinity))
    }
    const stops = [
      client.getQueryCache().subscribe(event => {
        const { query } = event
        if (event.type !== 'updated' || query.queryKey[0] !== 'workspace' || query.queryKey[1] !== id) return
        if (event.action.type === 'error' && query.queryKey[2] === 'tasks' && query.state.data && !isGone(event.action.error)) this.#askAgain(query as unknown as TaskQuery)
        if (event.action.type !== 'success') return
        if (this.#isSignedOut) {
          this.#isSignedOut = false
          this.#hear()
        }
        if (this.#again.delete(query.queryHash)) void client.invalidateQueries({ queryKey: query.queryKey, exact: true })
        else if (query.queryKey[2] === 'tasks') this.#catchUp(query as unknown as TaskQuery)
      }),
      onlineManager.subscribe(isOnline => isOnline && this.#hear()),
    ]
    // What "today" means in a filter changes at midnight, although nothing has happened to the tasks. Not everybody asks at
    // the same moment, because each page began its minutes at another one.
    let day = this.#today()
    const lookAtDay = () => {
      if (day === (day = this.#today())) return
      this.#stale(['workspace', id, 'tasks'], q => /"(today|week_start|month_start)/.test(JSON.stringify(q.queryKey[3])))
    }
    const minutes = setInterval(lookAtDay, 60_000)
    for (const list of this.#lists()) this.#catchUp(list) // what came while nobody listened
    let sleep: ReturnType<typeof setTimeout> | undefined
    const look = () => {
      clearTimeout(sleep)
      if (document.hidden) sleep = setTimeout(() => this.#disconnect(), times.asleep)
      else this.#connect()
      lookAtDay()
    }
    document.addEventListener('visibilitychange', look)
    look()
    return () => {
      clearTimeout(sleep)
      clearInterval(minutes)
      document.removeEventListener('visibilitychange', look)
      this.#disconnect()
      for (const stop of stops) stop()
    }
  }

  #connect() {
    if (this.#connection) return
    const connection = (this.#connection = new AbortController())
    let isOpen = false
    let refused = 0
    const poll = setInterval(() => !isOpen && this.#hear(), times.poll)
    connection.signal.addEventListener('abort', () => clearInterval(poll))
    const keepOpen = async () => {
      while (!connection.signal.aborted) {
        // Whatever is wrong with the connection, asking for the changes finds it out too, and says it.
        await listen(this.id, connection.signal, () => {
          isOpen = true
          refused = 0
          this.#hear()
        }).catch(() => undefined)
        isOpen = false
        const [first, most] = times.reconnect as [number, number]
        await pause(Math.random() * Math.min(most, first * 2 ** refused++))
      }
    }
    void keepOpen()
    this.#hear()
    void this.#read()
  }

  #disconnect() {
    this.#connection?.abort()
    this.#connection = undefined
    clearTimeout(this.#hearing)
    this.#hearing = undefined
  }

  /** Something is new, or could be. */
  #hear(after = Math.max(Math.random() * times.spread, this.#pulledAt + times.apart - performance.now())) {
    if (this.#connection && !this.#isSignedOut) this.#hearing ??= setTimeout(() => void this.#pull(), after)
  }

  async #pull() {
    this.#hearing = undefined
    if (this.#isPulling) {
      this.#isBehind = true
      return
    }
    this.#isPulling = true
    this.#pulledAt = performance.now() // The clock of the computer can be set back.
    try {
      do {
        this.#isBehind = false
        const life = this.#life
        const query = { since: this.#since, ...(this.#epoch && { epoch: this.#epoch }) }
        const { epoch, events, seq, more } = await ask('GET /workspaces/{workspace_id}/changes', { path: { workspace_id: this.id }, query })
        if (life !== this.#life) continue
        this.#epoch = epoch
        this.#take(events, seq)
        this.#isBehind ||= more
        void this.#read() // if that has stopped
      } while (this.#isBehind && this.#connection)
    } catch (fault) {
      this.#failures++
      await this.#recover(fault)
    } finally {
      this.#isPulling = false
    }
  }

  async #recover(fault: unknown) {
    const code = fault instanceof RequestFault && fault.code
    try {
      if (code === 'feed_expired') return await this.#beginAnew()
      // Whoever was removed sees that when the workspace itself is asked for.
      if (isGone(fault)) return void this.client.invalidateQueries({ queryKey: queries.workspace(this.id).queryKey, exact: true })
    } catch {
      // The server is gone meanwhile: as below.
    }
    // Whoever does not want to sign in is not asked again and again, but only when they load something.
    if (code === 'not_signed_in') this.#isSignedOut = true
    else setTimeout(() => this.#hear(), times.retry)
  }

  /** Too much has happened, or the server was restored from a backup: the numbers of before mean nothing any more. */
  async #beginAnew() {
    const { seq } = await this.client.fetchQuery({ ...queries.workspace(this.id), staleTime: 0 })
    this.#life++
    this.#changedAt.clear()
    this.#epoch = undefined
    this.#events = []
    this.#wanted.clear()
    this.#reading.clear()
    for (const id of this.#held.keys()) this.#held.set(id, new Map())
    this.#since = this.#from = seq
    // What is loaded now has a smaller number, and must count all the same, see `newest` in queries.ts.
    for (const q of this.client.getQueryCache().findAll({ queryKey: ['workspace', this.id, 'task'] }))
      if (q.queryKey.length === 4 && q.state.data) q.setState({ data: { ...q.state.data, seq: 0 } })
    this.#stale(['workspace', this.id], q => q.queryKey.length > 2)
  }

  #lists() {
    return this.client.getQueryCache().findAll({ queryKey: ['workspace', this.id, 'tasks'], predicate: q => !!q.state.data }) as unknown as TaskQuery[]
  }

  #stale(queryKey: QueryKey, predicate: (query: Query) => boolean = () => true) {
    for (const q of this.client.getQueryCache().findAll({ queryKey, predicate }))
      if (q.state.fetchStatus === 'fetching' && (q.state.data === undefined || !q.isActive())) this.#again.add(q.queryHash)
    void this.client.invalidateQueries({ queryKey, predicate })
  }

  #take = (events: Event[], seq: number) => notifyManager.batch(() => {
    const lists = this.#lists()
    this.#events.push(...events)
    if (this.#events.length > mostKept) this.#from = this.#events.splice(0, this.#events.length - mostKept).at(-1)!.seq
    this.#since = seq
    for (const e of events) {
      const project = changesTasksOf(e)
      if (project !== undefined) this.#changedAt.set(project, e.seq)
    }
    // Before the events, because every step calls #catchUp again.
    for (const list of lists) this.#upTo.set(list.state.data!, seq)
    this.#apply(events, lists)
    this.#staleBy(events)
  })

  /** Gives a list that has just arrived what has happened since the server read it. */
  #catchUp(list: TaskQuery) {
    const data = list.state.data!
    if (!this.#upTo.has(data)) for (const { items } of data.sections) this.#note(items, data.seq)
    const has = this.#upTo.get(data) ?? data.seq
    if (has >= this.#since) return
    // Not once more while it is being loaded, because that would begin again each time and perhaps never end.
    if (has < this.#from) return void (list.state.isInvalidated || this.#stale(list.queryKey, q => q.queryHash === list.queryHash))
    this.#upTo.set(data, this.#since)
    this.#apply(this.#after(has), [list])
  }

  #after = (seq: number) => this.#events.filter(e => e.seq > seq)

  /** Brings the tasks of these events into these lists. Of each task only its last state counts. */
  #apply(events: Event[], lists: TaskQuery[], isCounted = false) {
    const ofTasks = new Map<string, Event[]>()
    for (const e of events) if (e.task_id) ofTasks.set(e.task_id, [...(ofTasks.get(e.task_id) ?? []), e])
    for (const [id, own] of ofTasks) {
      const hint = hintOf(own, isCounted)
      const hints: Hints = new Map(lists.map(list => [list, hint]))
      // Whoever sees both projects gets both events of a move, and the task is still there.
      const last = own.findLast(e => comesOrGoes.test(e.kind))
      if (last && /deleted|purged|moved_out/.test(last.kind)) this.#settle(id, null, hints)
      else {
        const task = this.#newest(id, own)
        if (task) this.#settle(id, task, hints)
        else if (lists.some(l => own.some(e => this.#mayShow(l, e.project_id!))) && (hint.fields?.size !== 0 || this.#isKnown(id))) this.#want(id, hints)
      }
      for (const { kind, data, seq } of own) {
        const { changes, parent_id } = (data ?? {}) as Data
        this.#wantParent(changes?.parent_id?.[0] as string | null, seq)
        if (/^task\.(deleted|moved_out)$/.test(kind)) this.#wantParent(parent_id, seq)
        if (opensOrCloses(kind, changes)) {
          const blocked = this.#lists().flatMap(list => list.state.data!.sections.flatMap(s => s.items.filter(t => t.blocked_by.includes(id))))
          for (const task of new Set(blocked.map(t => t.id))) this.#wantNumbers(task, seq)
        }
      }
    }
  }

  #mayShow(list: TaskQuery, project: string) {
    return conditions(list.queryKey[3]).every(c => c.field !== 'project' || (c.values ?? []).includes(project) === (c.op === 'in'))
  }

  #note(items: TaskItem[], seq: number) {
    for (const item of items) if (!this.#readAt.has(item)) this.#readAt.set(item, seq)
  }

  #compare(a: TaskItem, b: TaskItem) {
    return a.version - b.version || (this.#readAt.get(a) ?? 0) - (this.#readAt.get(b) ?? 0)
  }

  /**
   * The newest copy that is loaded anywhere, brought up to date with these events of the task. Undefined if they do not say
   * enough for that.
   */
  #newest(id: string, events: Event[] = []) {
    let newest: TaskItem | undefined
    for (const list of this.#lists())
      for (const { items } of list.state.data!.sections) {
        let copy = items.find(t => t.id === id)
        const readAt = copy && this.#readAt.get(copy)!
        // What was read after the last event that is known here can hold changes that nobody has counted.
        if (!copy || readAt! > this.#since || readAt! < Math.max(...[null, copy.project_id].map(of => this.#changedAt.get(of) ?? 0))) continue
        for (const e of events) copy = copy && this.#withEvent(copy, e)
        if (copy && (!newest || this.#compare(copy, newest) > 0)) newest = copy
      }
    return newest
  }

  /** The task after an event, if that says everything. */
  #withEvent(copy: TaskItem, { kind, seq, version, at, data }: Event): TaskItem | undefined {
    const readAt = this.#readAt.get(copy)!
    if (readAt >= seq || (version && copy.version >= version)) return copy
    const { changes = {} } = (data ?? {}) as Data
    if (kind !== 'task.updated' || copy.version + 1 !== version || !Object.keys(changes).every(field => carried.has(field))) return undefined
    const next = { ...copy, ...Object.fromEntries(Object.entries(changes).map(([field, [, value]]) => [field, value])), version, updated_at: at }
    this.#note([next], readAt)
    return next
  }

  /** Where the person lives, as the server counts it. */
  #today() {
    const timeZone = this.client.getQueryData(queries.me.queryKey)?.timezone ?? 'UTC'
    return new Date().toLocaleDateString('en-CA', { timeZone })
  }

  #around(): Around {
    const { client, id } = this
    const me = client.getQueryData(queries.me.queryKey)
    // What is about to be loaded again is not known until then.
    const valid = <T>(queryKey: QueryKey, exact = false) =>
      client.getQueryCache().findAll({ queryKey, exact, predicate: q => !q.state.isInvalidated && !!q.state.data }).map(q => q.state.data as T)
    const opened = valid<ProjectBody>(['workspace', id, 'project'])
    const known = opened.flatMap(p => p.statuses ?? [])
    const [projects] = valid<ProjectItem[]>(queries.projects(id).queryKey, true) // and not the archived ones, which stand below it
    return {
      me: me?.id ?? '',
      timezone: me?.timezone ?? 'UTC',
      now: new Date(),
      categoryOf: status => known.find(s => s.id === status)?.category,
      isArchived: project => projects && !projects.some(p => p.id === project),
      optionsOf: field =>
        opened
          .flatMap(p => p.fields ?? [])
          .find(f => f.id === field && f.kind === 'select')
          ?.options.map(o => o.id),
    }
  }

  /** Puts a task into the lists, together with what was still open about it. */
  #settle(id: string, task: TaskItem | null, hints: Hints) {
    let read = 0
    for (const open of [this.#wanted, this.#reading]) {
      const older = open.get(id)
      if (older) hints = joined(older, hints)
      for (const { seq } of older?.values() ?? []) read = Math.max(read, seq)
      open.delete(id)
    }
    const held = this.#held.get(id)
    if (held) return void this.#held.set(id, joined(held, hints))
    const around = this.#around()
    for (const list of this.#lists()) {
      const was = list.state.data!
      const own = was.sections.flatMap(s => s.items.find(t => t.id === id) ?? [])[0]
      const hint = hints.get(list) ?? { first: 0, seq: 0, fields: new Set() }
      if (isBetween(hint, was, list.queryKey[3])) this.#askAgain(list)
      // Perhaps the server has sent this list, or this copy, with the change already.
      if (own && task ? this.#compare(own, task) >= 0 : (own ? this.#readAt.get(own)! : was.seq) >= hint.seq) continue
      const [data, isUnsure] = place(was, list.queryKey[3], id, task, around, hint)
      if (data !== was) this.#set(list, data)
      if (isUnsure) this.#askAgain(list)
    }
    for (const hint of hints.values())
      if (!hint.fields || hint.fields.has('status_id') || hint.fields.has('parent_id')) {
        this.#wantParent(task?.parent_id, hint.seq)
        break
      }
    // An event brought this state, but not the numbers for which the task was to be fetched.
    if (task && this.#readAt.get(task)! < read) this.#wantNumbers(id, read)
  }

  #set(list: TaskQuery, data: Tasks) {
    const was = list.state.data!
    this.#upTo.set(data, this.#upTo.get(was) ?? was.seq)
    this.client.setQueryData(list.queryKey, data)
  }

  /** Only the server knows. It is asked, but not after each of many changes. */
  #askAgain(list: TaskQuery) {
    const hash = list.queryHash
    if (this.#asking.has(hash)) return
    this.#asking.add(hash)
    const next = (this.#askedAt.get(hash) ?? 0) + times.askAgain
    setTimeout(
      () => {
        this.#asking.delete(hash)
        this.#askedAt.set(hash, Date.now())
        this.#stale(list.queryKey, q => q.queryHash === hash)
      },
      Math.max(0, next - Date.now()),
    )
  }

  #isKnown = (id: string) => !!this.#newest(id) || this.#wanted.has(id) || this.#reading.has(id)

  #want(id: string, hints: Hints) {
    for (const open of [this.#wanted, this.#reading]) {
      const older = open.get(id)
      if (older) hints = joined(older, hints)
      open.delete(id) // also from those on their way, because that answer may not know of this event
    }
    this.#wanted.set(id, hints)
    void this.#read()
  }

  /** A parent shows how many subtasks it has and how many are done. */
  #wantParent(id: string | null | undefined, seq: number) {
    if (id && this.#isKnown(id)) this.#wantNumbers(id, seq)
  }

  /** One that blocks these tasks may have been finished while they were on their way, and no list had them yet to show it. */
  #lookAtBlocking(tasks: TaskItem[], seq: number) {
    const since = this.#after(seq).filter(e => opensOrCloses(e.kind, ((e.data ?? {}) as Data).changes))
    for (const t of tasks) {
      const last = since.findLast(e => t.blocked_by.includes(e.task_id!))
      if (last && this.#isKnown(t.id)) this.#wantNumbers(t.id, last.seq)
    }
  }

  #wantNumbers(id: string, seq: number) {
    this.#want(id, new Map(this.#lists().map(list => [list, { first: seq, seq, fields: new Set() }])))
  }

  /** Fetches the wanted tasks together, once per second at most. */
  async #read() {
    if (this.#isReading) return
    this.#isReading = true
    await Promise.resolve() // the others of the same answer come along
    while (this.#wanted.size && this.#connection && !this.#isSignedOut) {
      const begun = Date.now()
      const life = this.#life
      this.#reading = new Map([...this.#wanted].slice(0, mostRead))
      const ids = [...this.#reading.keys()]
      for (const id of ids) this.#wanted.delete(id)
      try {
        const { items, seq } = await ask('POST /workspaces/{workspace_id}/tasks/read', { path: { workspace_id: this.id }, body: { ids } })
        await this.#prepare(items.map(t => t.project_id))
        await this.#reach(seq)
        this.#note(items, seq)
        if (life === this.#life) for (const [id, hints] of [...this.#reading]) this.#settle(id, items.find(t => t.id === id && !t.deleted_at) ?? null, hints)
        this.#lookAtBlocking(items, seq)
      } catch (fault) {
        this.#isSignedOut ||= fault instanceof RequestFault && fault.code === 'not_signed_in'
        if (life === this.#life) for (const [id, hints] of [...this.#reading]) this.#want(id, hints)
        await pause(times.retry)
      }
      await pause(Math.max(0, begun + times.read - Date.now()))
    }
    this.#isReading = false
  }

  /** Waits until the events up to this number are known, because an answer of the server can overtake them. */
  async #reach(seq: number) {
    const failures = this.#failures
    for (const life = this.#life; this.#since < seq && life === this.#life; ) {
      if (!this.#connection || this.#isSignedOut || failures !== this.#failures) throw new RequestFault('no_answer')
      this.#hear(0)
      await pause(100)
    }
  }

  /** Loads what the filters need to know about the tasks of these projects. */
  async #prepare(projects: string[]) {
    const filters = this.#lists().map(l => conditions(l.queryKey[3]))
    const needs: Promise<unknown>[] = []
    if (filters.some(f => f.some(c => c.field === 'status_category')))
      for (const project of new Set(projects)) needs.push(this.client.fetchQuery(queries.project(this.id, project)))
    if (filters.some(f => !f.some(c => c.field === 'project' && c.op === 'in'))) needs.push(this.client.fetchQuery(queries.projects(this.id)))
    await Promise.allSettled(needs) // What is missing afterwards, the server is asked for.
  }

  /** Everything but lists of tasks is loaded again when an event concerns it. */
  #staleBy(events: Event[]) {
    const keys = new Map<string, QueryKey>()
    const stale = (...rest: string[]) => keys.set(rest.join(' '), ['workspace', this.id, ...rest])
    const listsOf = new Set(events.map(changesTasksOf).filter(of => of !== undefined))
    let isEverything = false
    let isMe = false
    for (const { kind, data, project_id: project, task_id: task, version } of events) {
      const { changes = {}, parent_id } = (data ?? {}) as Data
      const [area, what] = kind.split('.') as [string, string]
      if (area === 'access') isEverything = true
      if (area === 'workspace') isMe = isEverything = true
      if (/^(member|role)$/.test(area)) for (const list of ['members', 'people', 'invitations']) stale(list)
      if (/^(member|role|project)$/.test(area)) for (const list of ['roles', 'access']) stale(list)
      if (!/^(task|comment|file|status)\.(?!purged)/.test(kind)) stale('audit')
      if (/^(invitation|label|type|view|import|export|webhook)$/.test(area)) stale(area + 's') // the list has the name of what is in it
      if (area === 'notification') stale('inbox')
      if (area === 'field') for (const what of ['fields', 'project', 'task']) stale(what)
      if (area === 'tasks') stale('task') // many were imported, without an event for each
      if (area === 'status') stale('project', project!)
      if (kind === 'status.deleted') stale('task') // its tasks have another one now, without an event for each
      if (area === 'project' && what !== 'reordered') {
        stale('projects')
        stale('project', project!)
        stale('people', project!)
      }
      if (task) {
        const shown = this.client.getQueryData<TaskBody>(['workspace', this.id, 'task', task])
        if (area === 'comment' || !shown || !version || shown.version < version) stale('task', task)
        else stale('task', task, 'history')
        for (const parent of [parent_id, ...((changes.parent_id ?? []) as (string | null)[])]) if (parent) stale('task', parent)
        for (const [key, shows] of this.client.getQueriesData<TaskBody>({ queryKey: ['workspace', this.id, 'task'] }))
          if (shows?.subtasks?.some(s => s.id === task) || shows?.links?.some(l => l.task.id === task)) stale('task', key[3] as string)
        if (/^(deleted|restored|purged|moved_out|moved_in)$/.test(what)) stale('bin', project!)
      }
    }
    if (isMe) void this.client.invalidateQueries({ queryKey: queries.me.queryKey, exact: true })
    if (isEverything) return this.#stale(['workspace', this.id])
    for (const key of keys.values()) this.#stale(key)
    const changed = events.filter(e => /^(project|status)\./.test(e.kind)).map(e => e.project_id!)
    if (changed.length) void this.#prepare(changed)
    if (listsOf.size)
      this.#stale(['workspace', this.id, 'tasks'], q => listsOf.has(null) || [...listsOf].some(project => this.#mayShow(q as unknown as TaskQuery, project!)))
  }

  /** The next page of a list, or of one column of a board. */
  async more(asked: Asked, status?: string): Promise<void> {
    const { queryKey } = queries.tasks(this.id, asked)
    const find = () => this.client.getQueryCache().find({ queryKey, exact: true }) as unknown as TaskQuery | undefined
    const sectionOf = (data?: Tasks) => data?.sections.find(s => s.status === status)
    const section = sectionOf(find()?.state.data)
    if (!section?.next) return
    const life = this.#life
    const page = await loadPage(this.id, asked, section)
    await this.#reach(page.seq!)
    const list = find()
    const now = sectionOf(list?.state.data)
    if (!list || !now || now.next !== section.next || life !== this.#life) return // it was loaded anew meanwhile
    // The list came anew and begins its next page at the same task, but knows more than this page, which would hide that.
    if (page.seq! < list.state.data!.seq) return this.more(asked, status)
    this.#catchUp(list)
    this.#note(page.items, page.seq!)
    const data = list.state.data!
    this.#set(list, { ...data, until: Math.max(data.until, page.seq!), sections: data.sections.map(s => (s.status === status ? append(s, page.items, page.next_cursor) : s)) })
    if (page.seq! < this.#from) this.#stale(queryKey, q => q.queryHash === list.queryHash)
    else this.#apply(this.#after(page.seq!), [list], true)
  }

  /**
   * A change of this person: at once on the screen, and then with the number of the server's answer, unless something newer
   * is there already. In between nothing else changes the task. If no answer comes, `release` ends that.
   */
  show(task: TaskItem, fields: string[], seq = 0) {
    this.#note([task], seq)
    if (!seq && !this.#held.has(task.id)) this.#held.set(task.id, new Map())
    const around = this.#around()
    for (const list of this.#lists()) {
      const own = list.state.data!.sections.flatMap(s => s.items.find(t => t.id === task.id) ?? [])[0]
      if (seq && own && this.#compare(own, task) >= 0) continue
      const [data, isUnsure] = place(list.state.data!, list.queryKey[3], task.id, task, around, { first: this.#since, seq: this.#since, fields: new Set(fields) })
      if (data !== list.state.data) this.#set(list, data)
      if (isUnsure) this.#askAgain(list)
    }
    if (!seq) return
    this.release(task.id, task)
    this.#lookAtBlocking([task], seq)
  }

  /** This person has just changed something, so there is something new. */
  look = () => this.#hear(0)

  /** What has happened to a task while it was held comes now. */
  release(id: string, answer?: TaskItem) {
    const hints = this.#held.get(id)
    this.#held.delete(id)
    if (!hints?.size) return
    const last = Math.max(...[...hints.values()].map(h => h.seq))
    if (answer && this.#readAt.get(answer)! >= last) this.#settle(id, answer, hints)
    else this.#want(id, hints)
  }
}

/** Tasks that this one blocks look different afterwards, also when it goes where this person cannot see it. */
const opensOrCloses = (kind: string, changes?: Changes) => !!changes?.status_id || /^task\.(deleted|restored|moved_out|moved_in)$/.test(kind)
const comesOrGoes = /^task\.(created|restored|deleted|purged|moved_out|moved_in)$/

/** The project whose tasks an event changes or hides without naming them, null for all, undefined for none. */
function changesTasksOf({ kind, project_id, data }: Event): string | null | undefined {
  // Tasks of other projects show whether one of this project blocks them.
  if (/^(label\.deleted|field\.changed|status\.deleted|project\.(access_changed|deleted|restored))$/.test(kind) || (kind === 'status.updated' && (data as Data).changes?.category)) return null
  return /^(project\.(reordered|archived|unarchived)|tasks\.imported)$/.test(kind) ? project_id : undefined
}

function hintOf(events: Event[], isCounted: boolean): Hint {
  const has = (kind: RegExp) => events.findLast(e => kind.test(e.kind))
  // Whoever was in the bin meanwhile was counted before.
  const created = has(/^task\.deleted$/) ? undefined : has(/^task\.(created|restored)$/)?.seq
  const isSmall = !has(comesOrGoes)
  const fields = events.flatMap(({ data }) => {
    const { changes = {}, description_changed } = (data ?? {}) as Data
    return [...Object.keys(changes), ...(description_changed ? ['description'] : [])]
  })
  return { first: events[0]!.seq, seq: events.at(-1)!.seq, created, isCounted, ...(isSmall && { fields: new Set(fields) }) }
}

function joined(older: Hints, newer: Hints): Hints {
  const both: Hints = new Map(older)
  for (const [list, b] of newer) {
    const a = older.get(list)
    if (a)
      both.set(list, {
        first: Math.min(a.first, b.first),
        seq: Math.max(a.seq, b.seq),
        created: b.created ?? a.created,
        fields: a.fields && b.fields && new Set([...a.fields, ...b.fields]),
        isCounted: a.isCounted && b.isCounted,
      })
    else both.set(list, b)
  }
  return both
}

const all = new Map<string, Live>()

/** There is one for each workspace, as long as the page lives. */
export function liveOf(client: QueryClient, id: string) {
  let live = all.get(id)
  if (live?.client !== client) all.set(id, (live = new Live(client, id)))
  return live
}
