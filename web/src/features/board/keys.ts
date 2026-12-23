import type { KeyboardEvent } from 'react'
import { statuses, type Task } from '../../demo/tasks'
import { withoutGliding } from '../../ui/Glide'
import { move } from '../tasks/fields'
import { openMoveTask } from '../tasks/MoveTask'

const cardOf = (key: string) => document.querySelector<HTMLElement>(`[data-card="${key}"]`)

/** Arrow keys go from card to card, with Ctrl+Shift they move the card. Enter opens it, M asks where to. */
export function boardKeys(e: KeyboardEvent<HTMLElement>, shown: Task[], show: (key: string) => void) {
  const card = e.target as HTMLElement
  const task = shown.find(t => t.key === card.dataset.card)
  if (!task) return
  const column = shown.filter(t => t.status === task.status)
  const at = column.indexOf(task)
  const statusAt = statuses.findIndex(s => s.id === task.status)

  if (e.ctrlKey && e.shiftKey) {
    const neighbour = statuses[statusAt + ({ ArrowRight: 1, ArrowLeft: -1 }[e.key] ?? NaN)]
    let change: (() => void) | undefined
    if (neighbour) change = () => move(task.key, neighbour.id)
    if (e.key === 'ArrowUp' && at > 0) change = () => move(task.key, task.status, column[at - 1]!.key)
    if (e.key === 'ArrowDown' && column[at + 1]) change = () => move(task.key, task.status, column[at + 2]?.key)
    if (e.key.startsWith('Arrow')) e.preventDefault()
    if (!change) return
    withoutGliding(change)
    cardOf(task.key)?.focus()
    return
  }
  if (e.ctrlKey || e.metaKey || e.altKey) return
  if (e.key === 'Enter') show(task.key)
  else if (e.key === 'm') openMoveTask(task.key)
  else if (e.key === 'ArrowDown' || e.key === 'j') cardOf(column[at + 1]?.key ?? '')?.focus()
  else if (e.key === 'ArrowUp' || e.key === 'k') cardOf(column[at - 1]?.key ?? '')?.focus()
  else if (e.key === 'ArrowRight' || e.key === 'ArrowLeft') {
    const beside = e.key === 'ArrowRight' ? statuses.slice(statusAt + 1) : statuses.slice(0, statusAt).reverse()
    const next = beside.map(s => shown.find(t => t.status === s.id)).find(t => t)
    if (next) cardOf(next.key)?.focus()
  } else return
  e.preventDefault()
}
