/** A text that somebody has begun and not sent. It stays on this device, also after the tab or the session has ended. */
export type Draft = {
  text: string
  at: string
  /** What the text was made from. With it the server finds out whether somebody else has changed it since. */
  base: { version: number; text: string }
  /** Sent along with a new comment, so that pressing twice, or losing the answer, makes one. */
  key: string
}

const begin = 'taskpro:draft:'
const longest = 30 * 86_400_000
/** With the person, because several can use one device. */
const nameOf = (person: string, place: string) => `${begin}${person}:${place}`

/** The browser may refuse to keep anything, for example in a private window. Then there are no drafts. */
function attempt<T>(what: () => T): T | undefined {
  try {
    return what()
  } catch {
    return undefined
  }
}

export const readDraft = (person: string, place: string) => attempt(() => JSON.parse(localStorage.getItem(nameOf(person, place))!) as Draft | null) ?? undefined
export const dropDraft = (person: string, place: string) => attempt(() => localStorage.removeItem(nameOf(person, place)))

export function keepDraft(person: string, place: string, draft: Omit<Draft, 'at'>) {
  attempt(() => localStorage.setItem(nameOf(person, place), JSON.stringify({ ...draft, at: new Date().toISOString() })))
}

/** For signing out on purpose, after which nothing of the person stays on the device. A session that ends keeps them. */
export const dropDraftsOf = (person: string) =>
  attempt(() => {
    for (const name of Object.keys(localStorage).filter(n => n.startsWith(nameOf(person, '')))) localStorage.removeItem(name)
  })

/** Those that nobody has come back to for 30 days, and those that nobody can read. */
export function dropOldDrafts(now = Date.now()) {
  attempt(() => {
    for (const name of Object.keys(localStorage).filter(n => n.startsWith(begin))) {
      const at = attempt(() => Date.parse((JSON.parse(localStorage.getItem(name)!) as Draft).at))
      if (!at || now - at > longest) localStorage.removeItem(name)
    }
  })
}
