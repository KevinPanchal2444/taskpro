import { useNavigate, useSearch } from '@tanstack/react-router'
import { createContext, use, useCallback, useMemo } from 'react'
import { changesOf, withChanges, type Kept, type Shown } from './address'

/** The saved view whose page is open. Without one the address says everything. */
const View = createContext<Kept | undefined>(undefined)
export const ShownFrom = View.Provider

/** What the page shows of the tasks, and how that is changed. It always goes through the address, so that a link shows the same. */
export function useShown() {
  const view = use(View)
  const address = useSearch({ strict: false }) as Shown
  const navigate = useNavigate()
  const shown = useMemo(() => (view ? withChanges(view, address) : address), [view, address])
  /** For the `search` of a link. */
  const to = useCallback((part: Partial<Shown>) => (old: object) => ({ ...old, ...(view ? changesOf(view, part) : part) }), [view])
  const show = useCallback((part: Partial<Shown>, replace = true) => void navigate({ to: '.', search: to(part), replace }), [navigate, to])
  return { shown, to, show }
}
