import type { KeyboardEvent } from 'react'
import { singleKeys } from '../../ui/singleKeys'
import { neighbours, type Column, type Place } from './columns'

export const cardOf = (id = '') => document.querySelector<HTMLElement>(`[data-card="${id}"]`)

type Acts = { onOpen: (id: string) => void; onMove?: (place: Place) => void; onAsk?: (id: string) => void }

/** Arrow keys go from card to card, with Ctrl+Shift they move the card. Enter opens it, M asks where to. */
export function boardKeys(e: KeyboardEvent<HTMLElement>, columns: Column<{ id: string }>[], { onOpen, onMove, onAsk }: Acts) {
  const id = (e.target as HTMLElement).dataset.card
  const columnAt = columns.findIndex(c => c.items.some(t => t.id === id))
  if (!id || columnAt < 0) return
  const { status, items } = columns[columnAt]!
  const at = items.findIndex(t => t.id === id)
  const sideways = { ArrowRight: 1, ArrowLeft: -1 }[e.key]

  if (e.ctrlKey && e.shiftKey) {
    if (!e.key.startsWith('Arrow')) return
    e.preventDefault()
    const beside = sideways && columns[columnAt + sideways]
    if (beside) onMove?.({ id, status: beside.status.id })
    if (e.key === 'ArrowUp' && at > 0) onMove?.({ id, status: status.id, before: items[at - 1]!.id })
    if (e.key === 'ArrowDown' && items[at + 1]) onMove?.({ id, status: status.id, before: items[at + 2]?.id })
    return
  }
  if (e.ctrlKey || e.metaKey || e.altKey || e.shiftKey || (/^[jkm]$/.test(e.key) && !singleKeys.get())) return
  if (e.key === 'Enter') onOpen(id)
  else if (e.key === 'm' && onAsk) onAsk(id)
  else if (e.key === 'ArrowDown' || e.key === 'j') cardOf(items[at + 1]?.id)?.focus()
  else if (e.key === 'ArrowUp' || e.key === 'k') cardOf(items[at - 1]?.id)?.focus()
  else if (sideways) {
    const others = sideways > 0 ? columns.slice(columnAt + 1) : columns.slice(0, columnAt).reverse()
    cardOf(others.find(c => c.items.length)?.items[0]!.id)?.focus()
  } else return
  e.preventDefault()
}

/** From a place on the screen to what the server is asked for. */
export function targetOf(columns: Column[], { id, status, before }: Place) {
  const column = columns.find(c => c.status.id === status)!
  return { status, ...neighbours(column, id, before) }
}
