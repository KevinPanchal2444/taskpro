import { useEffect, useLayoutEffect, useRef, useState } from 'react'
import { flushSync } from 'react-dom'

const spare = 8
const onPaper = matchMedia('print')

/** Only the rows that can be seen are drawn, and a few more; on paper all that are loaded. All have the same height, in rem. */
export function useRows(count: number, rem: number) {
  const box = useRef<HTMLDivElement>(null)
  const [height, setHeight] = useState(rem * 16)
  const [seen, setSeen] = useState({ first: 0, last: 30 })
  const [isPrinting, setPrinting] = useState(false)
  useEffect(() => {
    const listening = new AbortController()
    addEventListener('beforeprint', () => flushSync(() => setPrinting(true)), listening) // at once, because the paper does not wait
    addEventListener('afterprint', () => setPrinting(false), listening)
    return () => listening.abort()
  }, [])
  useLayoutEffect(() => {
    const { current: element } = box
    if (!element) return
    const look = () => {
      if (onPaper.matches) return // where the list is as long as all its rows
      const one = rem * parseFloat(getComputedStyle(document.documentElement).fontSize)
      setHeight(one)
      const first = Math.floor(element.scrollTop / one)
      const last = first + Math.ceil(element.clientHeight / one)
      setSeen(old => (old.first === first && old.last === last ? old : { first, last }))
    }
    look()
    element.addEventListener('scroll', look, { passive: true })
    const watcher = new ResizeObserver(look)
    watcher.observe(element)
    return () => {
      element.removeEventListener('scroll', look)
      watcher.disconnect()
    }
  }, [rem])

  /** Brings a row into view, below the head of the table. */
  const reach = (row: number) => {
    const { current: element } = box
    if (!element) return
    const head = element.querySelector<HTMLElement>('[data-head]')?.offsetHeight ?? 0
    const top = row * height
    if (top < element.scrollTop) element.scrollTop = top
    else if (top + height > element.scrollTop + element.clientHeight - head) element.scrollTop = top + height - element.clientHeight + head
  }
  const [from, to] = isPrinting ? [0, count] : [Math.max(0, seen.first - spare), Math.min(count, seen.last + spare)]
  return { box, height, reach, page: Math.max(1, seen.last - seen.first - 2), from, to, isPrinting }
}
