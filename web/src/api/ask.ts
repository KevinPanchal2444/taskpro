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

/** Whose data this page holds. */
let person: ProfileBody | undefined

/** Notes who is signed in. If that is somebody else than before, the page begins anew, and this never ends. */
export function recognise(now: ProfileBody) {
  if (person && person.id !== now.id) return startAnew('/')
  person = now
  return Promise.resolve(now)
}

/** Loads the page again at another address, so that nothing stays in its memory. */
export function startAnew(address: string) {
  location.replace(address)
  return new Promise<never>(() => {})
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
      return (await request(method, address, { body, signal })) as Endpoints[E]['answer']
    } catch (e) {
      const code = e instanceof RequestFault ? e.code : ''
      const need = code === 'confirmation_required' ? 'password' : code === 'not_signed_in' && person ? 'sign_in' : undefined
      if (!need || !(await meet(need))) throw e
    }
  }
}
