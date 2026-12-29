/**
 * What this browser keeps for one person, such as a text that is not sent yet. It stands under their id, because several
 * people can use one device, and all of it goes when they sign out on purpose. A session that ends keeps it.
 */
const placeOf = (person: string, name: string) => `taskpro:${person}:${name}`

/** The browser may refuse to keep anything, for example in a private window. */
export function attempt<T>(what: () => T): T | undefined {
  try {
    return what()
  } catch {
    return undefined
  }
}

/** Those who have signed out. A page that is closing must not write anything of them again. */
const forgotten = new Set<string>()

export const kept = (person: string, name: string) => attempt(() => localStorage.getItem(placeOf(person, name))) ?? undefined
export const drop = (person: string, name: string) => attempt(() => localStorage.removeItem(placeOf(person, name)))
export const keep = (person: string, name: string, value: string) => attempt(() => forgotten.has(person) || localStorage.setItem(placeOf(person, name), value))

export function forget(person: string) {
  forgotten.add(person)
  attempt(() => {
    for (const name of Object.keys(localStorage)) if (name.startsWith(placeOf(person, ''))) localStorage.removeItem(name)
  })
}
