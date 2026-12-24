import { createStore } from '../ui/store'
import type { Endpoints, ProfileBody } from './gen/types'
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
  return Promise.resolve(now)
}

/** Loads the page again at another address, so that nothing stays in its memory. */
export function startAnew(address: string) {
  location.replace(address)
  return new Promise<never>(() => {})
}

const isSignedOut = (fault: unknown) => fault instanceof RequestFault && fault.code === 'not_signed_in'

/** Sends something for the person of this page, and for nobody else. */
async function send(method: string, address: string, options: { body?: unknown; signal?: AbortSignal } = {}) {
  const once = () => request(method, address, { ...options, person })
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

/** All tabs share the sign-in, so they also leave together. */
const tabs = new BroadcastChannel('signing-out')
type Step = 'asked' | 'failed' | 'done'
tabs.onmessage = ({ data }: MessageEvent<{ person: string; step: Step }>) => void (person && person === data.person && leave(data.step))

function leave(step: Step) {
  if (step === 'done') return startAnew('/sign-in')
  leaving.set(() => step)
}

function leaveEverywhere(step: Step) {
  tabs.postMessage({ person, step })
  return leave(step)
}

export async function signOut() {
  await leaveEverywhere('asked')
  try {
    await send('POST', '/auth/sign-out')
  } catch (e) {
    if (!isSignedOut(e)) return leaveEverywhere('failed')
  }
  return leaveEverywhere('done')
}

type Sent<E extends keyof Endpoints> = Omit<Endpoints[E], 'answer'> & { signal?: AbortSignal }
type AnySent = { path?: Record<string, string>; query?: Record<string, string | number>; body?: unknown; signal?: AbortSignal }

/**
 * Asks an endpoint of the server. If the session has ended or the password is needed again, this waits for the person and
 * then sends the same once more, because the server has done nothing yet.
 */
export async function ask<E extends keyof Endpoints>(endpoint: E, ...given: object extends Sent<E> ? [Sent<E>?] : [Sent<E>]): Promise<Endpoints[E]['answer']> {
  const { path = {}, query = {}, body, signal } = (given[0] ?? {}) as AnySent
  const [method, pattern] = endpoint.split(' ') as [string, string]
  const asked = new URLSearchParams(Object.entries(query).map(([name, value]) => [name, String(value)])).toString()
  const address = pattern.replace(/\{(\w+)\}/g, (_, name: string) => encodeURIComponent(path[name]!)) + (asked && `?${asked}`)
  for (;;) {
    try {
      // Who is signed in is the one question that is not asked for somebody.
      return (await (endpoint === 'GET /me' ? request : send)(method, address, { body, signal })) as Endpoints[E]['answer']
    } catch (e) {
      const needsPassword = e instanceof RequestFault && e.code === 'confirmation_required'
      const need = needsPassword ? 'password' : person && isSignedOut(e) ? 'sign_in' : undefined
      if (!need || !(await meet(need))) throw e
    }
  }
}
