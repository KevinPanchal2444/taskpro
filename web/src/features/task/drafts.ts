import { attempt, drop, keep, kept } from '../../api/kept'

/** A text that somebody has begun and not sent. It stays on this device, also after the tab or the session has ended. */
export type Draft = {
  text: string
  at: string
  /** What the text was made from. With it the server finds out whether somebody else has changed it since. */
  base: { version: number; text: string }
  /** Sent along with a new comment, so that pressing twice, or losing the answer, makes one. */
  key: string
}

const longest = 30 * 86_400_000
const nameOf = (place: string) => `draft:${place}`

export const readDraft = (person: string, place: string) => attempt(() => JSON.parse(kept(person, nameOf(place))!) as Draft)
export const dropDraft = (person: string, place: string) => drop(person, nameOf(place))
export const keepDraft = (person: string, place: string, draft: Omit<Draft, 'at'>) => keep(person, nameOf(place), JSON.stringify({ ...draft, at: new Date().toISOString() }))

/** Those that nobody has come back to for 30 days, and those that nobody can read. Of everybody who uses this browser. */
export function dropOldDrafts(now = Date.now()) {
  attempt(() => {
    for (const name of Object.keys(localStorage).filter(n => /^taskpro:[^:]+:draft:/.test(n))) {
      const at = attempt(() => Date.parse((JSON.parse(localStorage.getItem(name)!) as Draft).at))
      if (!at || now - at > longest) localStorage.removeItem(name)
    }
  })
}
