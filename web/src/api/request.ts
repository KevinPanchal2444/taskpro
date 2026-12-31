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
    /** After a conflict what somebody else has changed, as it is now. */
    readonly current?: unknown,
  ) {
    super(code)
  }
}

/** It does not exist, or the person may not see it any more. */
export const isGone = (fault: unknown) => fault instanceof RequestFault && fault.code === 'not_found'

/** `person`: the id of the one whose page asks. If somebody else is signed in by now, the server says "not signed in". */
type Options = { body?: unknown; idempotencyKey?: string; person?: string; signal?: AbortSignal; onProgress?: (part: number) => void }

/** Asks the API. Who creates something makes one `idempotencyKey` for it and sends the same one when trying again. */
export async function request(method: string, path: string, { body, idempotencyKey, person, signal, onProgress }: Options = {}): Promise<unknown> {
  const headers = new Headers({ Accept: 'application/json' })
  const file = body instanceof Blob ? body : undefined
  if (file) {
    headers.set('Content-Type', 'application/octet-stream')
    // As RFC 8187 wants it, which leaves fewer signs as they are than encodeURIComponent.
    const name = encodeURIComponent((file instanceof File && file.name) || 'file').replace(/['()*]/g, sign => `%${sign.charCodeAt(0).toString(16).toUpperCase()}`)
    headers.set('Content-Disposition', `attachment; filename*=UTF-8''${name}`)
  } else if (body !== undefined) headers.set('Content-Type', 'application/json')
  if (idempotencyKey) headers.set('Idempotency-Key', idempotencyKey)
  if (person) headers.set('Taskpro-Person', person)
  const isQuestion = method === 'GET' || /\/tasks\/(query|board|read)$/.test(path)
  // Without a key nobody knows whether a change was made before the server gave up, so it is not sent twice.
  // A file that arrives twice belongs to nothing, and the server forgets it.
  const repeats = isQuestion || idempotencyKey || file ? 3 : 0
  const sent = file ?? (JSON.stringify(body) as string | undefined)
  // A change goes on when somebody closes the page at once: the screen has shown it already. Browsers refuse more than
  // 64 KB of this at a time, so only what is small gets it.
  const keepalive = !isQuestion && !(sent instanceof Blob) && (sent ?? '').length < 4000
  for (let repeated = 0; ; repeated++) {
    try {
      return await once(path, { method, headers, body: sent, signal, keepalive }, file && (onProgress ?? (() => {})))
    } catch (e) {
      if (!(e instanceof RequestFault) || e.code !== 'busy' || repeated === repeats) throw e
      await pause((Math.max(e.retryAfter, 2 ** repeated) + Math.random()) * 1000, signal)
    }
  }
}

async function once(path: string, init: RequestInit, onProgress?: (part: number) => void) {
  let answer, text
  try {
    const address = path.startsWith('/.well-known/') ? path : `/api/v1${path}`
    answer = await (onProgress ? sendFile(address, init, onProgress) : fetch(address, init))
    text = await answer.text()
  } catch (e) {
    if (init.signal?.aborted) throw e
    return unanswered()
  }
  const id = answer.headers.get('Taskpro-Request-Id') ?? ''
  const isFault = answer.headers.get('Content-Type')?.startsWith('application/problem+json')
  // Somebody else speaks for the server: a proxy while it is gone, or the sign-in page of a network. Every answer of ours has a number.
  if ((answer.status >= 502 && !isFault) || (answer.ok && !id)) return unanswered()
  onlineManager.setOnline(true)
  if (answer.ok && !text) return undefined
  let told
  try {
    told = JSON.parse(text)
  } catch {
    // The change was made, or not: the part that would tell is broken.
    throw new RequestFault(answer.ok && init.method !== 'GET' ? 'unsure' : 'internal', answer.status, id)
  }
  if (answer.ok) return told as unknown
  const retryAfter = Number(answer.headers.get('Retry-After')) || 0
  if (!isFault || typeof told?.code !== 'string') throw new RequestFault('internal', answer.status, id, [], retryAfter)
  throw new RequestFault(told.code, answer.status, id, told.errors, retryAfter, told.current)
}

/** Like `fetch`, which does not say how much of a file is on its way. */
const sendFile = (address: string, { method, headers, body, signal }: RequestInit, onProgress: (part: number) => void) =>
  new Promise<Response>((done, stop) => {
    const way = new XMLHttpRequest()
    way.open(method!, address)
    for (const [name, value] of headers as Headers) way.setRequestHeader(name, value)
    way.upload.onprogress = e => onProgress(e.loaded / e.total)
    way.onload = () => {
      const told = way.getAllResponseHeaders().trim().split(/[\r\n]+/).map(line => [line.slice(0, line.indexOf(':')), line.slice(line.indexOf(':') + 2)] as [string, string])
      done(new Response(way.responseText || null, { status: way.status, headers: told }))
    }
    way.onerror = () => stop(new TypeError('the file did not arrive'))
    way.onabort = () => stop(signal?.reason)
    if (signal?.aborted) return stop(signal.reason)
    signal?.addEventListener('abort', () => way.abort())
    way.send(body as Blob)
  })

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
