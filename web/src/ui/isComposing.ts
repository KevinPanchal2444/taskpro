import type { KeyboardEvent } from 'react'

/** The key belongs to the input method, for example Enter that takes a Japanese word. Safari says so only with the number. */
export const isComposing = (e: KeyboardEvent) => e.nativeEvent.isComposing || e.keyCode === 229
