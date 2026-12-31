import { readFileSync } from 'node:fs'
import { QueryClient, QueryObserver } from '@tanstack/react-query'
import { afterEach, beforeEach, expect, test, vi } from 'vitest'
import type { Event as Change, TaskItem } from '../gen/types'
import { queries } from '../queries'
import type { Asked, Tasks } from './lists'
import { conditions } from './lists'
import { Live } from './live'
import { PretendServer } from './pretend'

let server: PretendServer
let client: QueryClient
let isDown = false
let isSignedOut = false
let stop: (() => void) | undefined
/** Milliseconds until a question arrives, and until its answer does. */
let slowness = () => 0
const page = Object.assign(new EventTarget(), { hidden: false })
const seconds = (n: number) => vi.advanceTimersByTimeAsync(n * 1000)
const pause = (time: number) => new Promise<void>(done => setTimeout(done, time))

async function answer(address: string, init: RequestInit) {
  await pause(slowness())
  if (isDown) throw new TypeError('Failed to fetch')
  if (address.endsWith('/stream')) return server.stream(init.signal!)
  const said = server.answer(address, init.body ? (JSON.parse(init.body as string) as Record<string, unknown>) : {})
  if (isSignedOut) return refusal('not_signed_in')
  await pause(slowness())
  if (isDown) throw new TypeError('Failed to fetch')
  init.signal?.throwIfAborted()
  const headers = { 'Taskpro-Request-Id': 'r' }
  return typeof said === 'string' ? refusal(said) : Response.json(said, { headers })
}
const refusal = (code: string) =>
  new Response(JSON.stringify({ code }), { status: 410, headers: { 'Taskpro-Request-Id': 'r', 'Content-Type': 'application/problem+json' } })

beforeEach(() => {
  vi.useFakeTimers({ now: new Date('2027-03-10T12:00:00Z') })
  vi.stubGlobal('document', page)
  vi.stubGlobal('fetch', answer)
  page.hidden = false
  isDown = isSignedOut = false
  slowness = () => 0
  server = new PretendServer()
  client = new QueryClient({ defaultOptions: { queries: { retry: false, networkMode: 'always' } } })
  client.setQueryData(queries.me.queryKey, server.me)
})
afterEach(() => {
  stop?.()
  client.clear()
  vi.useRealTimers()
  vi.unstubAllGlobals()
})

/** Opens these lists as a page would, and keeps them up to date. */
async function open(...lists: Asked[]) {
  await Promise.all([client.fetchQuery(queries.workspace('w')), seconds(10)])
  const observers = lists.map(asked => new QueryObserver(client, queries.tasks('w', asked)))
  for (const o of observers) o.subscribe(() => undefined)
  const live = new Live(client, 'w')
  stop = live.start()
  await seconds(1)
  return { live, shown: observers.map(o => () => o.getCurrentResult().data as Tasks) }
}

const ids = (data: Tasks) => data.sections.map(s => s.items.map(t => t.id).join(' '))

/** What the list shows must be what the server would answer now, as far as it is loaded. */
function expectRight(data: Tasks, asked: Asked) {
  for (const { status, items, next, total } of data.sections) {
    const all = server.list([...conditions(asked), ...(status ? [{ field: 'status', op: 'in', values: [status] }] : [])], asked.sort)
    expect(items).toEqual(all.slice(0, items.length))
    if (!next) expect(items.length).toBe(all.length)
    if (total !== undefined) expect(total).toBe(Math.min(all.length, status ? Infinity : 1001))
  }
}

const categories = ['todo', 'in_progress', 'done'] as const
const setUp = (tasks = 3) => {
  server.addProject('ops', [...categories])
  server.addProject('web', [...categories])
  for (let i = 0; i < tasks; i++) server.create('ops')
}
const board: Asked = { board: 'ops' }
const mine: Asked = {
  filter: [
    { field: 'assignee', op: 'in', values: ['me'] },
    { field: 'status_category', op: 'not_in', values: ['done', 'cancelled'] },
  ],
  sort: [{ field: 'due_date', direction: 'asc' }],
  counts: true,
}

test('a change by somebody else is there within two seconds, without loading a list again', async () => {
  setUp()
  const { shown } = await open(board, mine)
  server.asked.length = 0
  server.change('ops0001', { title: 'Repair the pump', priority: 3 })
  await seconds(0.3)
  expect(shown[0]!().sections[0]!.items[0]).toMatchObject({ title: 'Repair the pump', priority: 3, version: 2 })
  expect(server.asked).toEqual(['changes'])
  server.change('ops0002', { status_id: 'ops-1', assignee_id: 'me' })
  await seconds(2)
  expect(ids(shown[0]!())).toEqual(['ops0001 ops0003', 'ops0002', ''])
  expect(ids(shown[1]!())).toEqual(['ops0002'])
  expect(server.asked.filter(a => /query|board/.test(a))).toEqual([])
})

test('while others work without a pause, it asks once a second and not after each change', async () => {
  setUp()
  const { shown } = await open(board)
  server.asked.length = 0
  for (let i = 0; i < 100; i++) {
    server.change('ops0001', { title: `Title ${i}` })
    await seconds(0.1)
  }
  expect(server.asked.length).toBeLessThan(13)
  await seconds(1)
  expectRight(shown[0]!(), board)
})

test('it goes on when the clock of the computer is set back', async () => {
  setUp()
  const { shown } = await open(board)
  vi.setSystemTime(Date.now() - 3_600_000)
  server.change('ops0001', { title: 'Later' })
  await seconds(2)
  expectRight(shown[0]!(), board)
})

test('a tab that slept for an hour catches up without loading everything again', async () => {
  setUp()
  const { shown } = await open(board)
  page.hidden = true
  page.dispatchEvent(new Event('visibilitychange'))
  await seconds(301)
  server.asked.length = 0
  for (let i = 0; i < 120; i++) server.change(`ops000${1 + (i % 3)}`, { priority: i % 5, title: `Title ${i}` })
  server.create('ops')
  server.delete('ops0002')
  await seconds(3600)
  expect(server.asked).toEqual([])
  page.hidden = false
  page.dispatchEvent(new Event('visibilitychange'))
  await seconds(2)
  expectRight(shown[0]!(), board)
  expect(ids(shown[0]!())).toEqual(['ops0001 ops0003 ops0004', '', ''])
  expect(server.asked.filter(a => a !== 'changes')).toEqual(['tasks/read'])
})

test('a task that this person moves stays where they put it, while older news of it comes in', async () => {
  setUp()
  server.create('ops', { parent_id: 'ops0003' })
  const { live, shown } = await open(board)
  const moveTo = (status_id: string) => live.show({ ...shown[0]!().sections.flatMap(s => s.items).find(t => t.id === 'ops0004')!, status_id }, ['status_id'])
  // Two moves, one after the other. The news of the first comes while the second is on its way.
  moveTo('ops-1')
  moveTo('ops-2')
  server.change('ops0004', { status_id: 'ops-1' })
  await seconds(3)
  expect(ids(shown[0]!())).toEqual(['ops0001 ops0002 ops0003', '', 'ops0004'])
  server.change('ops0004', { status_id: 'ops-2' })
  server.change('ops0004', { title: 'By somebody else' })
  const { seq } = server
  await seconds(3)
  live.show(server.shown(server.tasks.get('ops0004')!), ['status_id'], seq)
  await seconds(3)
  expectRight(shown[0]!(), board) // also the number of finished subtasks of its parent
  // Refused: it goes back, and what came meanwhile is there.
  const before = shown[0]!().sections[2]!.items[0]!
  moveTo('ops-0')
  server.change('ops0004', { priority: 4 })
  await seconds(3)
  expect(ids(shown[0]!())[0]).toContain('ops0004')
  live.show(before, ['status_id'])
  live.release(before.id)
  await seconds(3)
  expectRight(shown[0]!(), board)
})

test('a task is blocked as long as one that blocks it is open, also from another project', async () => {
  setUp()
  server.create('web')
  const { shown } = await open(board)
  const isBlocked = () => shown[0]!().sections.flatMap(s => s.items).find(t => t.id === 'ops0001')!.blocked
  server.block('ops0001', 'web0001')
  await seconds(3)
  expect(isBlocked()).toBe(true)
  for (const [change, isNow] of [
    [() => server.change('web0001', { status_id: 'web-2' }), false],
    [() => server.recategorise('web', 2, 'in_progress'), true],
    [() => server.delete('web0001'), false],
    [() => server.delete('web0001', null), true],
    [() => server.block('ops0001', 'web0001'), false],
  ] as const) {
    change()
    await seconds(3)
    expect(isBlocked()).toBe(isNow)
    expectRight(shown[0]!(), board)
  }
})

test('a new project, its tasks and an archived one', async () => {
  setUp()
  const all: Asked = { counts: true }
  const { shown } = await open(all)
  server.addProject('new', [...categories])
  server.create('new')
  await seconds(3)
  expect(ids(shown[0]!())[0]).toContain('new0001')
  server.archive('ops', true)
  await seconds(3)
  expect(ids(shown[0]!())).toEqual(['new0001'])
  expectRight(shown[0]!(), all)
})

test('when too much has happened, or the server was restored from a backup, everything is loaded again', async () => {
  setUp()
  const { shown } = await open(board, mine)
  server.mostBehind = 5
  isDown = true
  server.hangUp()
  for (let i = 0; i < 20; i++) server.change('ops0001', { priority: i % 5 })
  isDown = false
  await seconds(40)
  expectRight(shown[0]!(), board)
  server.events = server.events.slice(0, 6)
  server.epoch = 'second'
  server.tasks.delete('ops0003')
  server.hangUp()
  await seconds(40)
  expect(ids(shown[0]!())).toEqual(['ops0001 ops0002', '', ''])
  server.change('ops0002', { title: 'Afterwards' })
  await seconds(1)
  expectRight(shown[0]!(), board)
})

test('of a whole task the newest answer counts, until the server was restored from a backup', async () => {
  setUp()
  await open(board)
  const whole = { ...queries.task('w', 'ops0001'), enabled: false }
  const stopWatching = new QueryObserver(client, whole).subscribe(() => undefined)
  const comes = (seq: number, title: string) => {
    client.setQueryData(whole.queryKey, { ...server.tasks.get('ops0001')!, description: '', files: [], links: [], subtasks: [], watcher_ids: [], seq, title })
    return client.getQueryData(whole.queryKey)!.title
  }
  expect([comes(900, 'New'), comes(899, 'Old')]).toEqual(['New', 'New'])
  server.epoch = 'second'
  server.hangUp()
  await seconds(40)
  expect(comes(7, 'From the backup')).toBe('From the backup')
  stopWatching()
})

test('whoever does not want to sign in again is asked once, and sees everything after signing in', async () => {
  setUp()
  const { shown } = await open(board)
  isSignedOut = true
  server.asked.length = 0
  server.change('ops0001', { status_id: 'ops-1' })
  await seconds(300)
  expect(server.asked).toEqual(['changes'])
  isSignedOut = false
  void client.prefetchQuery(queries.project('w', 'ops'))
  await seconds(2)
  expectRight(shown[0]!(), board)
})

test('a filter with a text asks the server again, every ten seconds at most', async () => {
  setUp()
  const text: Asked = { filter: [{ field: 'text', op: 'contains', values: ['pump'] }], counts: true }
  const { shown } = await open(text)
  server.asked.length = 0
  for (let i = 0; i < 40; i++) {
    server.change('ops0001', { title: i % 2 ? `pump ${i}` : 'other' })
    await seconds(0.5)
  }
  await seconds(11)
  expectRight(shown[0]!(), text)
  expect(ids(shown[0]!())).toEqual(['ops0001'])
  expect(server.asked.filter(a => a === 'tasks/query').length).toBeLessThanOrEqual(4)
})

test('what changes while it is loaded for the first time is loaded once more', async () => {
  setUp()
  await open(board)
  slowness = () => 1_000
  const project = new QueryObserver(client, queries.project('w', 'web'))
  project.subscribe(() => undefined)
  await seconds(1.5) // The server has answered, and the answer is on its way.
  slowness = () => 0
  server.recategorise('web', 1, 'cancelled')
  await seconds(4)
  expect(project.getCurrentResult().data!.statuses[1]!.category).toBe('cancelled')
})

type Sample = Partial<TaskItem>
const ofProject: Asked = { filter: [{ field: 'project', op: 'in', values: ['ops'] }], sort: [] }

test('after a short interruption the changes are there within seconds, and a server that stays away is asked more and more seldom', async () => {
  setUp()
  const { shown } = await open(board)
  for (let i = 0; i < 20; i++) {
    server.hangUp()
    server.change('ops0001', { title: `While nobody listened ${i}` })
    await seconds(5.5)
    expectRight(shown[0]!(), board)
  }
  let asked = 0
  vi.stubGlobal('fetch', (address: string) => {
    asked += Number(address.endsWith('/stream'))
    return Promise.reject(new TypeError('Failed to fetch'))
  })
  server.hangUp()
  await seconds(600)
  expect(asked).toBeLessThan(80)
})

test('an invitation that was accepted leaves the open ones', async () => {
  await open()
  client.setQueryData(['workspace', 'w', 'invitations'], [])
  server.tell('member.joined', { person_id: 'you' })
  await seconds(2)
  expect(client.getQueryState(['workspace', 'w', 'invitations'])!.isInvalidated).toBe(true)
})

test('while only the changes fail, they are asked for seldom', async () => {
  setUp(150)
  const { live } = await open(ofProject)
  let asked = 0
  vi.stubGlobal('fetch', (address: string, init: RequestInit) => {
    if (!address.includes('/changes')) return answer(address, init)
    asked++
    return Promise.reject(new TypeError('Failed to fetch'))
  })
  server.change('ops0001', { priority: 1 })
  await seconds(2)
  const more = live.more(ofProject).catch(() => 'refused')
  const at = asked
  await seconds(60)
  expect(await more).toBe('refused')
  expect(asked - at).toBeLessThan(60)
})

test('what is overdue after midnight stands in the list "due before today"', async () => {
  setUp()
  const overdue: Asked = { filter: [{ field: 'project', op: 'in', values: ['ops'] }, { field: 'due_date', op: 'before', values: ['today'] }], counts: true }
  server.change('ops0001', { due_date: '2027-03-10' })
  const { shown } = await open(overdue)
  expect(ids(shown[0]!())).toEqual([''])
  await seconds(24 * 3600)
  server.change('ops0002', { title: 'Something else happens' })
  await seconds(60)
  expectRight(shown[0]!(), overdue)
})

test('"due today" the next day', async () => {
  setUp()
  const today: Asked = { filter: [{ field: 'project', op: 'in', values: ['ops'] }, { field: 'due_date', op: 'on', values: ['today'] }], counts: true }
  server.change('ops0001', { due_date: '2027-03-10' })
  const { shown } = await open(today)
  await seconds(24 * 3600)
  expectRight(shown[0]!(), today)
})

test.each([
  ['week_start', '2027-03-14T23:30:00Z'],
  ['month_start', '2027-03-31T23:30:00Z'],
])('"before the %s" when a new one has begun', async (since, evening) => {
  setUp()
  vi.setSystemTime(evening)
  const before: Asked = { filter: [{ field: 'project', op: 'in', values: ['ops'] }, { field: 'due_date', op: 'before', values: [since] }], counts: true }
  server.change('ops0001', { due_date: '2027-03-10' })
  const { shown } = await open(before)
  expect(ids(shown[0]!())).toEqual([''])
  await seconds(3600)
  expect(ids(shown[0]!())).toEqual(['ops0001'])
})

const samples = JSON.parse(readFileSync(new URL('../../../../testdata/events.json', import.meta.url), 'utf8')) as {
  task: Sample
  statuses: Record<string, (typeof categories)[number]>
  before: Sample[]
  cases: {
    name: string
    list: Omit<Asked, 'board'> & { board?: true }
    events: Partial<Change>[]
    after?: Record<string, Sample | null>
    asks: string[]
    shows: string[][]
    has?: Record<string, Sample>
  }[]
}

test.each(samples.cases)('$name', async ({ list, events, after = {}, asks, shows, has = {} }) => {
  const at = '2027-03-01T00:00:00Z'
  const keep = (id: string, sample: Sample) =>
    server.tasks.set(id, { completed_at: null, deleted_at: null, blocked_by: [], blocked: false, project_id: 'ops', key: 'OPS-1', number: 1, created_at: at, updated_at: at, ...samples.task, ...server.tasks.get(id), ...sample, id } as TaskItem)
  for (const project of ['ops', 'yard']) server.addProject(project, [])
  server.projects[0]!.statuses = Object.entries(samples.statuses).map(([id, category]) => ({ id, category }))
  for (const sample of samples.before) keep(sample.id!, sample)
  const { shown } = await open({ ...list, board: list.board && 'ops' })
  server.asked.length = 0
  for (const [id, sample] of Object.entries(after))
    if (sample) keep(id, sample)
    else server.tasks.delete(id)
  for (const { kind, ...more } of events) server.tell(kind!, { project_id: 'ops', ...more })
  await seconds(2)
  expect(ids(shown[0]!())).toEqual(shows.map(section => section.join(' ')))
  expect(server.read).toEqual(asks)
  expect(server.asked.filter(a => /query|board/.test(a))).toEqual([])
  const all = shown[0]!().sections.flatMap(s => s.items)
  for (const [id, values] of Object.entries(has)) expect(all.find(t => t.id === id)).toMatchObject(values)
})

/** The same numbers for the same seed, so that a fault can be found again. */
function randomly(seed: number) {
  let state = seed
  const next = () => {
    state = (state + 0x6d2b79f5) | 0
    let t = Math.imul(state ^ (state >>> 15), 1 | state)
    t = (t + Math.imul(t ^ (t >>> 7), 61 | t)) ^ t
    return ((t ^ (t >>> 14)) >>> 0) / 4294967296
  }
  const below = (n: number) => Math.floor(next() * n)
  return { next, below, one: <T>(all: readonly T[]) => all[below(all.length)]! }
}

test('a page that was read before its list was loaded anew is read again', async () => {
  setUp(130)
  const asked: Asked = { filter: [{ field: 'project', op: 'in', values: ['ops'] }] }
  const { live, shown } = await open(asked)
  // The answer with the next page is on its way for two seconds. Meanwhile a task is added that belongs there, and the list comes anew.
  let asks = 0
  slowness = () => (asks++ === 1 ? 2_000 : 0)
  const loaded = live.more(asked)
  await seconds(0.1)
  server.create('ops')
  void client.refetchQueries({ queryKey: queries.tasks('w', asked).queryKey })
  await seconds(3)
  await loaded
  expect(shown[0]!().sections[0]!.next).toBe(null)
  expectRight(shown[0]!(), asked)
})

const lists: Asked[] = [
  board,
  mine,
  { board: 'ops', filter: [{ field: 'label', op: 'any_of', values: ['red', 'blue'] }] },
  { board: 'ops', filter: [{ field: 'completed_at', op: 'not_before', values: ['today+1'] }] }, // as a board that leaves out what was finished long ago
  { filter: [{ field: 'project', op: 'in', values: ['ops'] }], counts: true },
  { filter: [{ field: 'priority', op: 'in', values: [3, 4] }], sort: [{ field: 'priority', direction: 'desc' }, { field: 'key', direction: 'asc' }], counts: true },
  { filter: [{ field: 'text', op: 'contains', values: ['7'] }] },
  {},
]

// TASKPRO_SEEDS=1000-1999 tries others, 200 of them in some 40 seconds.
const [first, last] = (process.env.TASKPRO_SEEDS ?? '1-15').split('-').map(Number) as [number, number]
test.each(Array.from({ length: last - first + 1 }, (_, i) => first + i))('500 random changes, slow answers, lost connections and a restart: %i', async seed => {
  const { next, below, one } = randomly(seed)
  vi.spyOn(Math, 'random').mockImplementation(next)
  setUp(seed % 3 ? 130 : 20)
  slowness = () => (next() < 0.1 ? next() * 4_000 : next() * 150)
  const { live, shown } = await open(...lists)
  const alive = (project?: string) => [...server.tasks.values()].filter(t => !t.deleted_at && (!project || t.project_id === project))
  const changes: (() => unknown)[] = [
    () => server.create(one(['ops', 'ops', 'web']), { assignee_id: one(['me', null]), priority: below(5), label_ids: one([[], ['red'], ['blue', 'red']]) }),
    () => server.change(one(alive()).id, { priority: below(5) }),
    () => server.change(one(alive()).id, { title: `Title ${below(100)}`, due_date: one([null, '2027-03-09', '2027-04-01']) }),
    () => server.change(one(alive()).id, { assignee_id: one(['me', 'you', null]) }),
    () => server.change(one(alive()).id, { label_ids: one([[], ['red'], ['green']]) }),
    () => server.change(one(alive('ops')).id, { status_id: `ops-${below(3)}` }),
    () => server.change(one(alive('ops')).id, { status_id: `ops-${below(3)}`, rank: `m${String(below(200)).padStart(5, '0')}x` }),
    () => server.change(one(alive('ops')).id, { rank: `m${String(below(200)).padStart(5, '0')}${below(9)}` }),
    () => {
      const [parent, child] = [one(alive('ops')), one(alive('ops'))]
      server.change(child.id, { parent_id: parent.id === child.id ? null : parent.id })
    },
    () => server.comment(one(alive()).id),
    () => {
      const [task, by] = [one(alive()), one(alive())]
      if (task.id !== by.id) server.block(task.id, by.id)
    },
    () => server.delete(one(alive()).id),
    () => {
      const task = one(alive())
      if (!server.projects.some(p => p.isArchived)) server.transfer(task.id, task.project_id === 'ops' ? 'web' : 'ops')
    },
    () => server.delete([...server.tasks.values()].find(t => t.deleted_at)?.id ?? server.create('ops'), null),
    () => live.more(one(lists), one([undefined, 'ops-0', 'ops-1'])).catch(() => undefined),
  ]
  const rare = [() => server.reorder('ops'), () => server.import('ops'), () => server.recategorise('ops', 1, one(['in_progress', 'done'])), () => server.archive('web', next() < 0.5)]
  for (let i = 0; i < 500; i++) {
    one(next() < 0.02 ? rare : changes)()
    if (i === 200) isDown = true
    if (i === 230) isDown = false
    if (i % 170 === 100) server.hangUp()
    await vi.advanceTimersByTimeAsync(next() < 0.3 ? 0 : next() * 400)
  }
  await seconds(60)
  lists.forEach((asked, i) => expectRight(shown[i]!(), asked))
  expect(shown[4]!().sections[0]!.items.length).toBeGreaterThan(15)
})
