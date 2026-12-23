import { useSyncExternalStore } from 'react'

/** A value that components can watch. The prototype keeps its data in such stores; nothing survives loading the page again. */
export function createStore<T>(value: T) {
  const watchers = new Set<() => void>()
  const store = {
    get: () => value,
    set(change: (old: T) => T) {
      value = change(value)
      for (const watcher of watchers) watcher()
    },
    watch(watcher: () => void) {
      watchers.add(watcher)
      return () => void watchers.delete(watcher)
    },
    use: () => useSyncExternalStore(store.watch, store.get),
  }
  return store
}
