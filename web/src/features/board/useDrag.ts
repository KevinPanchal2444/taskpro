import { useEffect, useEffectEvent, useRef, useState, type MouseEvent, type PointerEvent as ReactPointerEvent } from 'react'
import { flushSync } from 'react-dom'
import type { StatusId, Task } from '../../demo/tasks'
import { fly, isCalm, lift, timing } from '../../ui/Glide'
import { move } from '../tasks'

type Place = { key: string; status: StatusId; before?: string }
type Hand = { key: string; pointer: number; startX: number; startY: number; x: number; y: number; copy?: HTMLElement; wait?: number }

/**
 * Dragging: a copy of the card follows the hand, the card itself marks the place where it would land.
 * A mouse lifts it after 5 px. A finger has to rest on it for 250 ms, so that scrolling still works.
 */
export function useDrag(shown: Task[]) {
  const [place, setPlace] = useState<Place | null>(null)
  const hand = useRef<Hand | null>(null)
  const dropped = useRef(false)

  const pickUp = () => {
    const h = hand.current!
    const card = document.querySelector<HTMLElement>(`[data-card="${h.key}"]`)
    const task = shown.find(t => t.key === h.key)
    if (!card || !task) return
    h.copy = lift(card)
    if (!isCalm()) h.copy.animate({ scale: [1, 1.025] }, { ...timing('quick'), fill: 'forwards' })
    document.documentElement.setAttribute('data-dragging', '')
    getSelection()?.removeAllRanges()
    const column = shown.filter(t => t.status === task.status)
    setPlace({ key: h.key, status: task.status, before: column[column.indexOf(task) + 1]?.key })
    requestAnimationFrame(scrollAtEdges)
  }

  const scrollAtEdges = () => {
    const h = hand.current
    const board = document.querySelector<HTMLElement>('[data-board]')
    if (!h?.copy || !board) return
    const pull = (at: number, from: number, to: number) => (at < from + 56 ? (at - from - 56) / 5 : at > to - 56 ? (at - to + 56) / 5 : 0)
    const b = board.getBoundingClientRect()
    board.scrollLeft += pull(h.x, b.left, b.right)
    const list = document.querySelector<HTMLElement>('[data-slot]')?.parentElement
    if (list && list.scrollHeight > list.clientHeight) {
      const l = list.getBoundingClientRect()
      list.scrollTop += pull(h.y, l.top, l.bottom)
    }
    requestAnimationFrame(scrollAtEdges)
  }

  const end = useEffectEvent((land: boolean) => {
    const h = hand.current
    hand.current = null
    if (!h) return
    clearTimeout(h.wait)
    if (!h.copy) return
    document.documentElement.removeAttribute('data-dragging')
    dropped.current = true
    setTimeout(() => (dropped.current = false), 60)
    const from = h.copy.getBoundingClientRect()
    h.copy.remove()
    flushSync(() => {
      setPlace(null)
      if (land && place) move(place.key, place.status, place.before)
    })
    const card = document.querySelector<HTMLElement>(`[data-card="${h.key}"]`)
    if (card && !card.dataset.landing) fly(card, from)
  })

  const onMove = useEffectEvent((e: PointerEvent) => {
    const h = hand.current
    if (!h || e.pointerId !== h.pointer) return
    h.x = e.clientX
    h.y = e.clientY
    if (!h.copy) {
      const far = Math.hypot(h.x - h.startX, h.y - h.startY) >= 5
      if (far && h.wait !== undefined) end(false)
      if (!far || h.wait !== undefined) return
      pickUp()
      if (!h.copy) return
    }
    h.copy!.style.translate = `${h.x - h.startX}px ${h.y - h.startY}px`
    const column = document.elementFromPoint(h.x, h.y)?.closest<HTMLElement>('[data-status]')
    if (!column) return
    const below = [...column.querySelectorAll<HTMLElement>('[data-card]:not([data-slot])')].find(card => {
      const { y, height } = card.getBoundingClientRect()
      // A card that is still gliding counts where it will stand.
      const gliding = parseFloat(getComputedStyle(card).translate.split(' ')[1] ?? '') || 0
      return h.y < y - gliding + height / 2
    })
    const next: Place = { key: h.key, status: column.dataset.status as StatusId, before: below?.dataset.card }
    setPlace(old => (old && old.status === next.status && old.before === next.before ? old : next))
  })

  useEffect(() => {
    const listening = new AbortController()
    const options = { signal: listening.signal }
    addEventListener('pointermove', onMove, options)
    addEventListener('pointerup', () => end(true), options)
    addEventListener('pointercancel', () => end(false), options)
    // Esc puts the card back, and nothing else hears of it.
    addEventListener('keydown', e => e.key === 'Escape' && hand.current?.copy && (e.stopPropagation(), end(false)), { ...options, capture: true })
    addEventListener('touchmove', e => hand.current?.copy && e.preventDefault(), { ...options, passive: false })
    return () => {
      listening.abort()
      end(false)
    }
  }, [])

  return {
    place,
    onPointerDown(e: ReactPointerEvent) {
      const key = (e.target as Element).closest<HTMLElement>('[data-card]')?.dataset.card
      if (!key || e.button !== 0 || hand.current) return
      hand.current = { key, pointer: e.pointerId, startX: e.clientX, startY: e.clientY, x: e.clientX, y: e.clientY }
      if (e.pointerType !== 'mouse')
        hand.current.wait = window.setTimeout(() => {
          delete hand.current!.wait
          pickUp()
        }, 250)
    },
    // The press at the end of a drag does not open the task.
    onClickCapture(e: MouseEvent) {
      if (dropped.current) e.stopPropagation()
    },
  }
}
