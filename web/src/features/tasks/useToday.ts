import { useSyncExternalStore } from 'react'
import { addDays, today } from './dates'

const all = new Set<() => void>()
let timer: ReturnType<typeof setTimeout> | undefined

function look() {
  clearTimeout(timer)
  for (const tell of all) tell()
  const midnight = new Date(`${addDays(today(), 1)}T00:00`).getTime()
  timer = setTimeout(look, midnight - Date.now() + 50)
}

/** One clock for all, because every card asks. */
function listen(tell: () => void) {
  all.add(tell)
  if (all.size === 1) {
    document.addEventListener('visibilitychange', look)
    look()
  }
  return () => {
    all.delete(tell)
    if (all.size) return
    clearTimeout(timer)
    document.removeEventListener('visibilitychange', look)
  }
}

/** The day it is here. Whoever leaves the page open over midnight, or opens the lid in the morning, sees the new one. */
export const useToday = () => useSyncExternalStore(listen, today, today)
