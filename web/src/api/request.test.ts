import { onlineManager } from '@tanstack/react-query'
import { afterEach, beforeEach, expect, test, vi } from 'vitest'
import { request } from './request'

const fault = (status: number, code: string, more = {}, headers = {}) =>
  new Response(JSON.stringify({ status, code, request_id: 'r1', ...more }), {
    status,
    headers: { 'Content-Type': 'application/problem+json', 'Taskpro-Request-Id': 'r1', ...headers },
  })
const busy = (seconds = '1') => fault(503, 'busy', {}, { 'Retry-After': seconds })

const fetched = vi.fn<typeof fetch>()
/** Gives these answers one after the other, the last one again and again. */
const answers = (...all: (() => Response)[]) => {
  let at = 0
  fetched.mockImplementation(async () => all[Math.min(at++, all.length - 1)]!())
}
beforeEach(() => {
  vi.useFakeTimers()
  vi.stubGlobal('fetch', fetched)
  vi.spyOn(Math, 'random').mockReturnValue(0.5)
  onlineManager.setOnline(true)
})
afterEach(() => {
  vi.useRealTimers()
  vi.restoreAllMocks()
  vi.unstubAllGlobals()
  fetched.mockReset()
})

test('sends JSON and the key, and gives back what the server said', async () => {
  answers(() => json({ id: 7 }))
  expect(await request('POST', '/workspaces', { body: { name: 'Depot' }, idempotencyKey: 'k' })).toEqual({ id: 7 })
  const [address, init] = fetched.mock.calls[0]!
  expect([address, init!.method, init!.body]).toEqual(['/api/v1/workspaces', 'POST', '{"name":"Depot"}'])
  expect(Object.fromEntries(init!.headers as Headers)).toEqual({ accept: 'application/json', 'content-type': 'application/json', 'idempotency-key': 'k' })
  answers(() => new Response(null, { status: 204, headers: { 'Taskpro-Request-Id': 'r3' } }))
  expect(await request('DELETE', '/me/sessions/1')).toBeUndefined()
  expect((fetched.mock.lastCall![1]!.headers as Headers).has('Content-Type')).toBe(false)
})

test('a small change goes on when the page is left, up to what browsers allow', async () => {
  answers(() => json({}))
  const goesOn = async (method: string, path: string, body?: unknown) => {
    await request(method, path, { body })
    return fetched.mock.lastCall![1]!.keepalive
  }
  expect(await goesOn('PATCH', '/workspaces/1/tasks/1', { changes: { priority: 1 } })).toBe(true)
  expect(await goesOn('DELETE', '/workspaces/1/tasks/1')).toBe(true)
  expect(await goesOn('PATCH', '/workspaces/1/tasks/1', { changes: { description: 'x'.repeat(4000) } })).toBe(false)
  expect(await goesOn('POST', '/workspaces/1/tasks/query', {})).toBe(false)
  expect(await goesOn('GET', '/me')).toBe(false)
})

// An answer of the server always has a number.
const json = (body: unknown) => Response.json(body, { headers: { 'Taskpro-Request-Id': 'r3' } })

const errors = [{ field: 'name', code: 'required', message: 'Write a name' }]
test.each([
  ['a wrong field', () => fault(422, 'validation_failed', { errors }), { code: 'validation_failed', status: 422, fields: errors, requestId: 'r1' }],
  ['a limit', () => fault(429, 'too_many_requests', {}, { 'Retry-After': '30' }), { code: 'too_many_requests', retryAfter: 30, fields: [] }],
  [
    'a page that is no fault of the API',
    () => new Response('<h1>Oh</h1>', { status: 500, headers: { 'Taskpro-Request-Id': 'r2' } }),
    { code: 'internal', requestId: 'r2' },
  ],
  ['JSON from somebody else', () => Response.json({ code: 'made_up' }, { status: 400 }), { code: 'internal', status: 400 }],
  ['a sign-in page of a network', () => new Response('<h1>Hello</h1>'), { code: 'no_answer' }],
  ['a fault without a body', () => new Response('null', { status: 500, headers: { 'Content-Type': 'application/problem+json' } }), { code: 'internal' }],
  ['half an answer', () => new Response('{"id', { headers: { 'Taskpro-Request-Id': 'r4' } }), { code: 'internal', requestId: 'r4' }],
  ['a proxy without its server', () => new Response('<h1>Bad gateway</h1>', { status: 502 }), { code: 'no_answer' }],
])('%s', async (_, answer, expected) => {
  answers(answer)
  await expect(request('GET', '/me')).rejects.toMatchObject(expected)
  expect(fetched).toHaveBeenCalledOnce()
  expect(onlineManager.isOnline()).toBe(expected.code !== 'no_answer')
})

test('half an answer to a change leaves open whether it was made', async () => {
  answers(() => new Response('{"id', { headers: { 'Taskpro-Request-Id': 'r4' } }))
  await expect(request('POST', '/x')).rejects.toMatchObject({ code: 'unsure' })
})

test('no network is told as such, and the next answer ends it', async () => {
  fetched.mockRejectedValueOnce(new TypeError('Failed to fetch'))
  await expect(request('GET', '/me')).rejects.toMatchObject({ code: 'no_answer' })
  expect(onlineManager.isOnline()).toBe(false)
  answers(() => json({}))
  await request('GET', '/me')
  expect(onlineManager.isOnline()).toBe(true)
})

test.each([
  ['a question', 'GET', undefined, '1', [0, 1500, 4000, 8500]],
  ['a change with its key', 'POST', 'k', '1', [0, 1500, 4000, 8500]],
  ['a question that needs a body', 'POST', undefined, '1', [0, 1500, 4000, 8500], '/workspaces/1/tasks/query'],
  ['a change without a key', 'POST', undefined, '1', [0]],
  ['a server that needs longer', 'GET', undefined, '3', [0, 3500, 7000, 11500]],
])('busy: %s', async (_, method, idempotencyKey, seconds, times, path = '/x') => {
  const start = Date.now()
  const asked: number[] = []
  answers(() => {
    asked.push(Date.now() - start)
    return busy(seconds)
  })
  const end = expect(request(method, path, { idempotencyKey })).rejects.toMatchObject({ code: 'busy' })
  await vi.runAllTimersAsync()
  await end
  expect(asked).toEqual(times)
  expect(fetched.mock.calls.every(c => (c[1]!.headers as Headers).get('Idempotency-Key') === (idempotencyKey ?? null))).toBe(true)
})

test('busy once, then an answer', async () => {
  answers(busy, () => json('here'))
  const answer = request('GET', '/x')
  await vi.runAllTimersAsync()
  expect(await answer).toBe('here')
})

test('whoever leaves the page while the server thinks is not told that it is gone', async () => {
  fetched.mockRejectedValue(new DOMException('', 'AbortError'))
  await expect(request('GET', '/x', { signal: AbortSignal.abort() })).rejects.toMatchObject({ name: 'AbortError' })
  expect(onlineManager.isOnline()).toBe(true)
})

test('whoever leaves the page ends the waiting', async () => {
  answers(busy)
  const leaving = new AbortController()
  const end = expect(request('GET', '/x', { signal: leaving.signal })).rejects.toMatchObject({ name: 'AbortError' })
  await vi.advanceTimersByTimeAsync(100)
  leaving.abort()
  await end
  await vi.runAllTimersAsync()
  expect(fetched).toHaveBeenCalledOnce()
  expect(onlineManager.isOnline()).toBe(true)
})
