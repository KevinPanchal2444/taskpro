import { useLayoutEffect, useRef } from 'react'
import { cardOf } from './keys'

/** A card that a key has moved is drawn somewhere else, and gets the focus there. `time`: how long that may take. */
export function useFocused(time = 300) {
  const focused = useRef<string>(undefined)
  useLayoutEffect(() => {
    // Its old place is gone, so the focus is nowhere, or useKeptFocus.ts has given it to the title.
    if (focused.current && document.activeElement?.matches('body, h1')) cardOf(focused.current)?.focus()
  })
  return (id: string) => {
    focused.current = id
    setTimeout(() => {
      if (focused.current === id) focused.current = undefined
    }, time)
  }
}
