import type { ProjectItem } from '../../api/gen/types'
import { createStore } from '../../ui/store'

const key = 'taskpro-favourites'

/** Ids of projects. Only this browser knows them, and without a memory of its own only this page. */
const favourites = createStore<string[]>(read())

function read() {
  try {
    const kept: unknown = JSON.parse(localStorage.getItem(key) ?? '[]')
    return Array.isArray(kept) ? kept.filter(id => typeof id === 'string') : []
  } catch {
    return []
  }
}

export const useFavourites = favourites.use

export function toggleFavourite(id: string) {
  favourites.set(all => (all.includes(id) ? all.filter(other => other !== id) : [...all, id]))
  try {
    localStorage.setItem(key, JSON.stringify(favourites.get()))
  } catch {
    // It holds until the page is closed.
  }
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
