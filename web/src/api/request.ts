import { onlineManager } from '@tanstack/react-query'

export type FieldFault = { field: string; code: string; message: string }

/** Why the server did not do what it was asked. The codes are those of the API, and `no_answer`. */
export class RequestFault extends Error {
  override name = 'RequestFault'
  constructor(
    readonly code: string,
    readonly status = 0,
    readonly requestId = '',
    readonly fields: FieldFault[] = [],
    /** Seconds. */
    readonly retryAfter = 0,
  ) {
    super(code)
  }
}

type Options = { body?: unknown; idempotencyKey?: string; signal?: AbortSignal }

/** Asks the API. Who creates something makes one `idempotencyKey` for it and sends the same one when trying again. */
export async function request(method: string, path: string, { body, idempotencyKey, signal }: Options = {}): Promise<unknown> {
  const headers = new Headers({ Accept: 'application/json' })
  if (body !== undefined) headers.set('Content-Type', 'application/json')
  if (idempotencyKey) headers.set('Idempotency-Key', idempotencyKey)
  // Without a key nobody knows whether a change was made before the server gave up, so it is not sent twice.
  const repeats = method === 'GET' || idempotencyKey ? 3 : 0
  for (let repeated = 0; ; repeated++) {
    try {
      return await once(path, { method, headers, body: JSON.stringify(body), signal })
    } catch (e) {
      if (!(e instanceof RequestFault) || e.code !== 'busy' || repeated === repeats) throw e
      await pause((Math.max(e.retryAfter, 2 ** repeated) + Math.random()) * 1000, signal)
    }
  }
}

async function once(path: string, init: RequestInit) {
  let answer, text
  try {
    answer = await fetch(`/api/v1${path}`, init)
    text = await answer.text()
  } catch (e) {
    if (init.signal?.aborted) throw e
    return unanswered()
  }
  const id = answer.headers.get('Taskpro-Request-Id') ?? ''
  const isFault = answer.headers.get('Content-Type')?.startsWith('application/problem+json')
  // A proxy in front of the server speaks for it while it is gone.
  if (answer.status >= 502 && !isFault) return unanswered()
  onlineManager.setOnline(true)
  if (answer.ok && !text) return undefined
  let told
  try {
    told = JSON.parse(text)
  } catch {
    throw new RequestFault('internal', answer.status, id)
  }
  if (answer.ok) return told as unknown
  const retryAfter = Number(answer.headers.get('Retry-After')) || 0
  throw new RequestFault(isFault ? told.code : 'internal', answer.status, id, isFault ? told.errors : [], retryAfter)
}

function unanswered(): never {
  onlineManager.setOnline(false)
  throw new RequestFault('no_answer')
}

const pause = (time: number, signal?: AbortSignal) =>
  new Promise<void>((done, stop) => {
    const timer = setTimeout(done, time)
    signal?.addEventListener('abort', () => {
      clearTimeout(timer)
      stop(signal.reason)
    })
  })
