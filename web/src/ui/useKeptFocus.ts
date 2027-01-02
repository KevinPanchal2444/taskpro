import { useEffect } from 'react'

/** The heading that got the focus because nobody else took it. */
let standIn: Element | undefined

/**
 * When the element with the focus goes away, because another page opened or a form gave way to its result, the browser
 * gives the focus to nothing: keys begin at the top again, and a screen reader falls silent. Then the heading gets it.
 */
export function useKeptFocus() {
  useEffect(() => {
    let last: Element | undefined
    let page: string | undefined // of the heading that was seen last
    let timer: ReturnType<typeof setTimeout> | undefined
    let wasLost = false
    const look = () => {
      timer = undefined
      const heading = document.querySelector<HTMLElement>('main h1')
      if (!heading) return // The page is still loading. This runs again when it is there.
      const isElsewhere = page !== undefined && page !== location.pathname
      const isLost = document.activeElement === document.body && (isElsewhere || (!!last && !last.isConnected))
      // It may have gone just now, and whoever gives it back needs until the next drawing. So it is lost at the second look.
      if (isLost && !wasLost) {
        wasLost = true
        timer = setTimeout(look, 100)
        return
      }
      wasLost = false
      page = location.pathname
      if (!isLost) return
      heading.tabIndex = -1
      heading.focus({ preventScroll: true })
      standIn = heading
    }
    // Later, because dialogs, menus and lists that give the focus back themselves do so with a timer.
    const watcher = new MutationObserver(() => (timer ??= setTimeout(look, 100)))
    watcher.observe(document.body, { childList: true, subtree: true })
    const note = (e: FocusEvent) => void (last = e.target as Element)
    document.addEventListener('focusin', note, true)
    return () => {
      clearTimeout(timer)
      watcher.disconnect()
      document.removeEventListener('focusin', note, true)
    }
  }, [])
}

/**
 * After a change a row may have moved or gone. Then the focus goes to its button, or to the page, and not to nothing.
 * The row may go only some drawings after the answer, so this looks until the focus is lost or somebody has moved it.
 */
export function keepFocus(button: string) {
  const before = document.activeElement
  const end = performance.now() + 1000
  const look = () => {
    const now = document.activeElement
    // The news about a change can come before the answer to it. Then the row was gone early, and the heading stands in.
    if (now === document.body || now === standIn) (document.querySelector<HTMLElement>(button) ?? document.querySelector<HTMLElement>('main'))?.focus()
    else if (now === before && performance.now() < end) requestAnimationFrame(look)
  }
  requestAnimationFrame(look)
}
