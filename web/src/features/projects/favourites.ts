import { whoIsHere } from '../../api/ask'
import type { ProjectItem } from '../../api/gen/types'
import { attempt, keep, kept } from '../../api/kept'
import { createStore } from '../../ui/store'

/** Ids of projects. Only this browser knows them, and if it keeps nothing, only this page. */
const favourites = createStore<string[] | undefined>(undefined)

function read() {
  const ids: unknown = attempt(() => JSON.parse(kept(whoIsHere()!, 'favourites') ?? '[]'))
  return Array.isArray(ids) ? ids.filter(id => typeof id === 'string') : []
}

export const useFavourites = () => favourites.use() ?? read()

export function toggleFavourite(id: string) {
  const all = favourites.get() ?? read()
  const now = all.includes(id) ? all.filter(other => other !== id) : [...all, id]
  favourites.set(() => now)
  keep(whoIsHere()!, 'favourites', JSON.stringify(now))
}

const mostEntries = 10

/** What stands in the navigation: every favourite, and then others until there are ten. */
export function entriesOf(projects: ProjectItem[], favourites: string[]) {
  const sorted = byName(projects)
  const first = sorted.filter(p => favourites.includes(p.id))
  const others = sorted.filter(p => !favourites.includes(p.id))
  return [...first, ...others.slice(0, Math.max(0, mostEntries - first.length))]
}

export const byName = <T extends { name: string }>(all: T[]) => all.toSorted((a, b) => a.name.localeCompare(b.name))
