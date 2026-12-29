import { afterAll, beforeAll, expect, test } from 'vitest'
import type { ProfileBody, ProjectBody, ProjectItem, TaskItem, TaskPageBody } from '../src/api/gen/types'
import { filled, type Filled, type Somebody } from './filled'

let server: Filled
beforeAll(async () => void (server = await filled()), 300_000)
afterAll(() => server?.stop(), 60_000)

/** What is drawn of a list or a board, as text. */
// Not `innerText`: Firefox and WebKit leave out the cards that are out of sight, and the pages stand at different places.
const seen = ({ page }: Somebody) =>
  page.locator('[data-column], [data-row]').evaluateAll(all => all.map(e => e.textContent!.replace(/\s+/g, ' ')).join('\n'))

/** The same numbers for the same seed, so that a fault can be seen again. */
function dice(seed: number) {
  return (sides: number) => {
    seed = (seed * 1664525 + 1013904223) % 2 ** 32
    return Math.floor((seed / 2 ** 32) * sides)
  }
}

/** Changes tasks at random through the API, as other people and programs do, each change a moment after the last. */
async function work({ page }: Somebody, seed: number, changes: number, pause: number) {
  // With the cookie of this person, but without a page.
  const ask = async <Answer>(method: string, path: string, data?: object): Promise<{ status: number; body: Answer }> => {
    for (;;) {
      const answer = await page.context().request.fetch(`${server.address}/api/v1${path}`, { method, data }).catch(() => undefined)
      if (answer && answer.status() !== 503) return { status: answer.status(), body: (await answer.json().catch(() => undefined)) as Answer }
      await page.waitForTimeout(300) // the server is started again once in between
    }
  }
  const { body: me } = await ask<ProfileBody>('GET', '/me')
  const workspace = `/workspaces/${me.workspaces[0]!.id}`
  const { body: projects } = await ask<{ items: ProjectItem[] }>('GET', `${workspace}/projects`)
  const { body: project } = await ask<ProjectBody>('GET', `${workspace}/projects/${projects.items[0]!.id}`)
  const statuses = project.statuses.map(s => s.id)
  const tasks = `${workspace}/tasks`
  const { body: all } = await ask<TaskPageBody>('POST', `${tasks}/query`, { filter: [{ field: 'project', op: 'in', values: [project.id] }], limit: 200 })
  const known = new Map(all.items.map(t => [t.id, t]))
  const gone: TaskItem[] = []
  const roll = dice(seed)
  const pick = () => [...known.values()][roll(known.size)]!
  let good = 0
  for (let i = 0; i < changes; i++) {
    const task = pick()
    const edit = (changes: object) => ask<TaskItem & { current?: TaskItem }>('PATCH', `${tasks}/${task.id}`, { base_version: task.version, changes })
    const kinds = [
      () => edit({ priority: roll(5) }),
      () => edit({ title: `Task ${roll(1000)}` }),
      () => edit({ due_date: roll(4) ? `2030-01-0${1 + roll(9)}` : null }),
      () => edit({ status_id: statuses[roll(3)] }),
      () => ask<TaskItem>('POST', `${tasks}/${task.id}/move`, { status_id: statuses[roll(3)] }),
      () => {
        const other = pick()
        return ask<TaskItem>('POST', `${tasks}/${task.id}/move`, { status_id: other.status_id, ...(other !== task && { after_id: other.id }) })
      },
      () => ask<TaskItem>('POST', tasks, { project_id: project.id, title: `New ${i}`, status_id: statuses[roll(3)] }),
      () => ask<undefined>('POST', `${tasks}/${task.id}/comments`, { body: 'Hello' }),
      async () => {
        known.delete(task.id)
        gone.push(task)
        return ask<undefined>('DELETE', `${tasks}/${task.id}`)
      },
      () => ask<TaskItem>('POST', `${tasks}/${(gone.shift() ?? task).id}/restore`),
    ]
    const { status, body } = await kinds[roll(kinds.length)]!()
    if (status < 300) good++
    // After a conflict with the other one the answer says how the task is now.
    const now = (body as { current?: TaskItem } | undefined)?.current ?? (body as TaskItem | undefined)
    if (now?.version) known.set(now.id, now)
    await page.waitForTimeout(pause)
  }
  return good
}

test('two browsers show the same after 500 random changes, a lost connection and a restart of the server', { timeout: 300_000 }, async () => {
  await server.project('OPS', 60)
  const list = '/w/blue-door/p/OPS?layout=list&columns=key,title,status,priority,assignee,labels,due_date&sort=-priority,due_date'
  const [ann, bob] = [await server.signIn('ann@example.com', list), await server.signIn('bob@example.com', list)]
  const board = await bob.page.context().newPage()
  await board.goto('/w/blue-door/p/OPS')
  await board.locator('[data-card]').first().waitFor()
  const all: Somebody[] = [ann, bob, { ...bob, page: board }]
  for (const { page } of all) await page.setViewportSize({ width: 1280, height: 3000 }) // so that everything is drawn

  const seeds = (process.env.TASKPRO_SEEDS ?? '1-2').split('-').map(Number)
  const working = Promise.all([ann, bob].map((somebody, i) => work(somebody, seeds[i]!, 250, 40)))

  await ann.page.waitForTimeout(6_000)
  await ann.page.route(/\/(stream|changes|query|board|read)/, route => route.abort())
  await ann.page.waitForTimeout(3_000)
  await server.restart()
  const [a, b] = await working
  expect(a! + b!).toBeGreaterThan(400)
  // Only now, because a later change of the same task would hide that an earlier one was missed.
  await ann.page.unroute(/\/(stream|changes|query|board|read)/)

  // What a page shows that is opened now is the truth. The others may take half a minute until they are connected again.
  const fresh = await bob.page.context().newPage()
  await fresh.setViewportSize({ width: 1280, height: 3000 })
  const truth: string[] = []
  for (const path of [list, '/w/blue-door/p/OPS']) {
    await fresh.goto(path)
    await fresh.locator('[data-card], [data-row]').first().waitFor()
    truth.push(await seen({ ...bob, page: fresh }))
  }
  for (const [i, somebody] of all.entries()) await expect.poll(() => seen(somebody), { timeout: 40_000, interval: 500 }).toBe(truth[i < 2 ? 0 : 1])
})
