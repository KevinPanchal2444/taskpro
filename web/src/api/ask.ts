import { createStore } from '../ui/store'
import type { Endpoints, ProfileBody } from './gen/types'
import { attempt, forget } from './kept'
import { request, RequestFault } from './request'

type Need = 'sign_in' | 'password'

/** What the server wants before it goes on. Each has a dialog, which says here whether the person did it. */
export const needs = createStore<{ [N in Need]?: (isMet: boolean) => void }>({})
const waiting: { [N in Need]?: Promise<boolean> } = {}

/** Several requests can find out at the same moment; they share one dialog. */
const meet = (need: Need) =>
  (waiting[need] ??= new Promise<boolean>(answer => needs.set(old => ({ ...old, [need]: answer }))).finally(() => {
    delete waiting[need]
    needs.set(old => ({ ...old, [need]: undefined }))
  }))

/** The id of the one whose data this page holds. */
let person: string | undefined

/** Notes who is signed in. If that is somebody else than before, the page begins anew, and this never ends. */
export function recognise(now: ProfileBody) {
  if (person && person !== now.id) return startAnew('/')
  person = now.id
  const step = meanwhile.get(now.id)
  if (!step) return Promise.resolve(now)
  void leave(step)
  return new Promise<never>(() => {})
}

/** Loads the page again at another address, so that nothing stays in its memory. */
export function startAnew(address: string) {
  location.replace(address)
  return new Promise<never>(() => {})
}

const isSignedOut = (fault: unknown) => fault instanceof RequestFault && fault.code === 'not_signed_in'

let hasAsked = false
/** When somebody signed out in this browser the last time. */
const lastLeft = 'taskpro-left'

/** Sends something for the person of this page, and for nobody else. Only who is signed in is not asked for somebody. */
async function send(method: string, address: string, options: Extra & { body?: unknown } = {}) {
  const isWho = method === 'GET' && address === '/me'
  if (isWho) meanwhile.clear() // the answer is newer than what was said before
  const once = () => request(method, address, { ...options, person: isWho ? undefined : person })
  // The browser asks this first question before any script runs. Its answer is too old if somebody has signed out since then.
  if (isWho && !hasAsked && attempt(() => Number(localStorage.getItem(lastLeft)) > performance.timeOrigin)) await once().catch(() => {})
  if (isWho) hasAsked = true
  try {
    return await once()
  } catch (e) {
    if (!person || !isSignedOut(e)) throw e
    // Whoever confirms the password, here or in another tab, gets a new token. What was on its way with the old one is
    // refused, and goes again when the browser has the new one.
    await new Promise(done => setTimeout(done, 500))
    return once()
  }
}

/** How far signing out is. From its beginning main.tsx shows nothing else, so that nothing of the person is left, also without the server. */
export const leaving = createStore<'' | 'asked' | 'failed'>('')

/** Who is signed in on this page, also while they are signing out. */
export const whoIsHere = () => person

/** All tabs share the sign-in, so they also leave together. */
const tabs = new BroadcastChannel('signing-out')
type Step = 'asked' | 'failed' | 'done'
/** Who signed out in another tab while this one was still asking who is signed in. */
const meanwhile = new Map<string, Step>()
tabs.onmessage = ({ data }: MessageEvent<{ person: string; step: Step }>) => {
  if (!person) meanwhile.set(data.person, data.step)
  else if (person === data.person) void leave(data.step)
}

let tooLate: ReturnType<typeof setTimeout> | undefined
function leave(step: Step) {
  clearTimeout(tooLate)
  // The tab that asks the server can be closed before the answer comes. Then the others say so, a little later than it would.
  if (step === 'asked') tooLate = setTimeout(() => leaving.set(() => 'failed'), longest + 5_000)
  if (step === 'done') {
    forget(person!) // once more: since the beginning somebody may have written in a new tab
    return startAnew('/sign-in')
  }
  leaving.set(() => step)
}

function leaveEverywhere(step: Step) {
  tabs.postMessage({ person, step })
  return leave(step)
}

const longest = 20_000

export async function signOut() {
  await leaveEverywhere('asked')
  try {
    await send('POST', '/auth/sign-out', { signal: AbortSignal.timeout(longest) })
  } catch (e) {
    if (!isSignedOut(e)) return leaveEverywhere('failed')
  }
  attempt(() => localStorage.setItem(lastLeft, String(Date.now())))
  return leaveEverywhere('done')
}

/** `idempotencyKey`: the same one when trying again, so that nothing is created twice. `onProgress`: how much of a file has gone, from 0 to 1. */
type Extra = { idempotencyKey?: string; signal?: AbortSignal; onProgress?: (part: number) => void }
type Sent<E extends keyof Endpoints> = Omit<Endpoints[E], 'answer'> & Extra
type AnySent = { path?: Record<string, string>; query?: Record<string, string | number>; body?: unknown } & Extra

/**
 * Asks an endpoint of the server. If the session has ended or the password is needed again, this waits for the person and
 * then sends the same once more, because the server has done nothing yet.
 */
export async function ask<E extends keyof Endpoints>(endpoint: E, ...given: object extends Sent<E> ? [Sent<E>?] : [Sent<E>]): Promise<Endpoints[E]['answer']> {
  const { path = {}, query = {}, ...rest } = (given[0] ?? {}) as AnySent
  const [method, pattern] = endpoint.split(' ') as [string, string]
  const asked = new URLSearchParams(Object.entries(query).map(([name, value]) => [name, String(value)])).toString()
  const address = pattern.replace(/\{(\w+)\}/g, (_, name: string) => encodeURIComponent(path[name]!)) + (asked && `?${asked}`)
  for (;;) {
    try {
      return (await send(method, address, rest)) as Endpoints[E]['answer']
    } catch (e) {
      const needsPassword = e instanceof RequestFault && e.code === 'confirmation_required'
      const need = needsPassword ? 'password' : person && isSignedOut(e) ? 'sign_in' : undefined
      if (!need || !(await meet(need))) throw e
    }
  }
}

/**
 * Waits at the live connection of a workspace and calls `hear` when something is new there. Ends with the connection, also
 * if nothing has come for a minute, not even a sign of life.
 */
export async function listen(workspace: string, signal: AbortSignal, hear: () => void) {
  const end = new AbortController()
  const stop = () => end.abort()
  signal.addEventListener('abort', stop)
  let silence = setTimeout(stop, 60_000)
  try {
    const headers = { Accept: 'text/event-stream', ...(person && { 'Taskpro-Person': person }) }
    const { ok, body } = await fetch(`/api/v1/workspaces/${workspace}/stream`, { headers, signal: end.signal })
    if (!ok || !body) return
    const reader = body.getReader()
    for (let part = await reader.read(); !part.done; part = await reader.read()) {
      clearTimeout(silence)
      silence = setTimeout(stop, 60_000)
      if (part.value.includes(100)) hear() // the "d" of "data:"; signs of life have no letters but ": open"
    }
  } finally {
    clearTimeout(silence)
    signal.removeEventListener('abort', stop)
    stop()
  }
}
