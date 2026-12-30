import { plainClass } from '../../ui/Button'
import { rowWidthClass } from '../../ui/small'

/** A row of the lists here: a sign, the name, what is said about it, and at its end a button. */
export const rowClass =
  `${rowWidthClass} flex min-h-[3rem] items-center gap-3 rounded-control px-2 [transition:background_var(--time-quick)] hover:bg-hover max-medium:rounded-none max-medium:py-1 max-medium:ps-4 max-medium:pe-1`
export const nameClass = 'min-w-0 flex-1 max-medium:wrap-anywhere medium:truncate'
export const noteClass = 'text-muted max-medium:text-small'
export const rowButtonClass = `${plainClass} shrink-0 max-medium:size-[2.75rem]`
/** What belongs together in a row, and stands below each other on narrow screens. */
export const wordsClass = 'flex min-w-0 flex-1 items-center gap-x-4 max-medium:flex-col max-medium:items-start'
