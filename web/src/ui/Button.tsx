import type { ComponentProps } from 'react'
import { Icon } from './Icon'
import { Tooltip } from './Tooltip'

const buttonClass =
  "relative inline-flex min-h-control-list items-center justify-center gap-[0.4375rem] max-w-full rounded-control px-3 py-1 text-center wrap-anywhere no-underline [transition:background_var(--time-quick),box-shadow_var(--time-quick),scale_var(--time-press)_var(--curve-arrive)] active:scale-97 disabled:scale-none disabled:cursor-default disabled:bg-transparent disabled:text-muted aria-busy:after:size-[0.875rem] aria-busy:after:animate-working aria-busy:after:rounded-full aria-busy:after:border-2 aria-busy:after:border-line-strong aria-busy:after:border-bs-transparent aria-busy:after:content-[''] max-medium:in-[[role=dialog]]:min-h-[2.75rem] forced-colors:border"

/** Also for a link that looks like a button. `set` is a filter that is chosen, and the only one that stands on paper too. */
export const buttonLooks = {
  normal: `${buttonClass} print:hidden bg-ink/7 font-[500] text-inherit hover:bg-ink/12`,
  main: `${buttonClass} print:hidden bg-action font-[600] text-on-action hover:bg-action-hover`,
  delete: `${buttonClass} print:hidden bg-danger font-[600] text-on-danger`,
  set: `${buttonClass} bg-selected font-[500] text-inherit inset-ring inset-ring-action`,
}

/** A button that is only a symbol. */
export const plainClass =
  'inline-grid size-control-list place-items-center rounded-control text-muted print:hidden [transition:background_var(--time-quick),color_var(--time-quick),scale_var(--time-press)_var(--curve-arrive)] hover:bg-hover hover:text-ink active:scale-97'

/** The buttons at the end of a form or a dialog. */
export const endsClass =
  'mt-6 flex flex-wrap justify-end gap-2 *:min-h-[2.25rem] *:px-4 in-data-wide:mt-4 in-data-wide:border-bs in-data-wide:border-line in-data-wide:pt-4'

type Props = ComponentProps<'button'> & {
  /** One main button on a page or in a dialog. `delete` only in the dialog that asks. */
  kind?: 'main' | 'delete'
  icon?: string
  /** Something is on its way: a mark turns, and a second press does nothing. */
  working?: boolean
}

export function Button({ kind, icon, working, children, onClick, ...rest }: Props) {
  return (
    <button
      type="button"
      className={buttonLooks[kind ?? 'normal']}
      aria-busy={working || undefined}
      onClick={e => (working ? e.preventDefault() : onClick?.(e))}
      {...rest}
    >
      {icon && <Icon name={icon} className={kind === 'main' ? 'text-[1rem]' : undefined} />}
      {children}
    </button>
  )
}

/** Only for close, search, more, add, copy link and attach. Everything else has a word beside its symbol. */
export function IconButton({ icon, name, ...rest }: ComponentProps<'button'> & { icon: string; name: string }) {
  return (
    <Tooltip text={name}>
      <button type="button" className={plainClass} aria-label={name} {...rest}>
        <Icon name={icon} />
      </button>
    </Tooltip>
  )
}
