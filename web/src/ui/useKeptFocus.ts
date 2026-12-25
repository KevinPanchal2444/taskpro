import { useEffect } from 'react'

/**
 * When the element with the focus goes away, because another page opened or a form gave way to its result, the browser
 * gives the focus to nothing: keys begin at the top again, and a screen reader falls silent. Then the heading gets it.
 */
export function useKeptFocus() {
  useEffect(() => {
    let last: Element | undefined
    let page: string | undefined // of the heading that was seen last
    let timer: ReturnType<typeof setTimeout> | undefined
    const look = () => {
      timer = undefined
      const heading = document.querySelector<HTMLElement>('main h1')
      if (!heading) return // The page is still loading. This runs again when it is there.
      const isElsewhere = page !== undefined && page !== location.pathname
      page = location.pathname
      if (document.activeElement !== document.body || (!isElsewhere && (!last || last.isConnected))) return
      heading.tabIndex = -1
      heading.focus({ preventScroll: true })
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

/** After a change a row may have moved or gone. Then the focus goes to its button, or to the page, and not to nothing. */
export const keepFocus = (button: string) =>
  requestAnimationFrame(() => {
    if (document.activeElement !== document.body) return
    ;(document.querySelector<HTMLElement>(button) ?? document.querySelector<HTMLElement>('main'))?.focus()
  })
