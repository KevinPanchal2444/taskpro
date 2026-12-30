import { useEffect, useEffectEvent, useRef, useState, type MouseEvent, type PointerEvent as ReactPointerEvent } from 'react'
import { flushSync } from 'react-dom'
import { fly, isCalm, lift, timing } from '../../ui/Glide'
import type { Column, Place } from './columns'
import { cardOf } from './keys'

type Hand = { id: string; pointer: number; startX: number; startY: number; x: number; y: number; copy?: HTMLElement; wait?: number }

/**
 * Dragging: a copy of the card follows the hand, the card itself marks the place where it would land.
 * A mouse lifts it after 5 px. A finger has to rest on it for 250 ms, so that scrolling still works.
 */
export function useDrag(columns: Column<{ id: string }>[], onMove: ((place: Place) => void) | undefined) {
  const [place, setPlace] = useState<Place | null>(null)
  const hand = useRef<Hand | null>(null)
  const dropped = useRef(false)

  const placeOf = (id: string): Place | undefined => {
    const column = columns.find(c => c.items.some(t => t.id === id))
    return column && { id, status: column.status.id, before: column.items[column.items.findIndex(t => t.id === id) + 1]?.id }
  }

  /** Where the card would land if the hand let it go now. */
  const placeBelow = (h: Hand): Place | undefined => {
    const column = document.elementFromPoint(h.x, h.y)?.closest<HTMLElement>('[data-column]')
    if (!column) return
    const below = [...column.querySelectorAll<HTMLElement>('[data-card]')].find(card => {
      if (card.dataset.card === h.id) return false
      const { y, height } = card.getBoundingClientRect()
      // A card that is still gliding counts where it will stand.
      const gliding = parseFloat(getComputedStyle(card).translate.split(' ')[1] ?? '') || 0
      return h.y < y - gliding + height / 2
    })
    return { id: h.id, status: column.dataset.column!, before: below?.dataset.card }
  }

  const pickUp = () => {
    const h = hand.current!
    const card = cardOf(h.id)
    const from = placeOf(h.id)
    if (!card || !from) return
    h.copy = lift(card)
    if (!isCalm()) h.copy.animate({ scale: [1, 1.025] }, { ...timing('quick'), fill: 'forwards' })
    document.documentElement.setAttribute('data-dragging', '')
    getSelection()?.removeAllRanges()
    setPlace(from)
    requestAnimationFrame(follow)
  }

  /** Once for each drawing, and what is asked before what is changed: otherwise Safari arranges the whole page for each question. */
  const follow = () => {
    const h = hand.current
    const board = document.querySelector<HTMLElement>('[data-board]')
    if (!h?.copy || !board) return
    const next = placeBelow(h)
    if (next) setPlace(old => (old && old.status === next.status && old.before === next.before ? old : next))
    const pull = (at: number, from: number, to: number) => (at < from + 56 ? (at - from - 56) / 5 : at > to - 56 ? (at - to + 56) / 5 : 0)
    const list = document.querySelector('[data-slot]')?.closest('ol')?.parentElement
    const [b, l] = [board.getBoundingClientRect(), list?.getBoundingClientRect()]
    h.copy.style.translate = `${h.x - h.startX}px ${h.y - h.startY}px`
    board.scrollBy(pull(h.x, b.left, b.right), pull(h.y, b.top, b.bottom)) // down only in a calendar
    if (l) list!.scrollBy(0, pull(h.y, l.top, l.bottom))
    requestAnimationFrame(follow)
  }

  const end = useEffectEvent((lands: boolean) => {
    const h = hand.current
    hand.current = null
    if (!h) return
    clearTimeout(h.wait)
    if (!h.copy) return
    const { id, copy } = h
    document.documentElement.removeAttribute('data-dragging')
    dropped.current = true
    setTimeout(() => (dropped.current = false), 60)
    const was = placeOf(id)
    const to = lands && (placeBelow(h) ?? place) // The hand may have moved since the last drawing.
    if (to && (was?.status !== to.status || was.before !== to.before)) onMove?.(to)
    // What has moved is drawn with a timer. Until then the card stays where the hand let it go.
    setTimeout(() => {
      const from = copy.getBoundingClientRect()
      copy.remove()
      flushSync(() => setPlace(null))
      const card = cardOf(id)
      if (card && !card.dataset.landing) fly(card, from)
    })
  })

  const onPointerMove = useEffectEvent((e: PointerEvent) => {
    const h = hand.current
    if (!h || e.pointerId !== h.pointer) return
    h.x = e.clientX
    h.y = e.clientY
    if (!h.copy) {
      const far = Math.hypot(h.x - h.startX, h.y - h.startY) >= 5
      if (far && h.wait !== undefined) end(false)
      if (!far || h.wait !== undefined) return
      pickUp()
    }
  })

  useEffect(() => {
    const listening = new AbortController()
    const options = { signal: listening.signal }
    addEventListener('pointermove', onPointerMove, options)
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
      const id = (e.target as Element).closest<HTMLElement>('[data-card]')?.dataset.card
      if (!onMove || !id || e.button !== 0 || hand.current) return
      hand.current = { id, pointer: e.pointerId, startX: e.clientX, startY: e.clientY, x: e.clientX, y: e.clientY }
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
