import type { ComponentProps } from 'react'
import { Icon } from './Icon'
import { Tooltip } from './Tooltip'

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
      className={`button ${kind ?? ''}`}
      aria-busy={working || undefined}
      onClick={e => (working ? e.preventDefault() : onClick?.(e))}
      {...rest}
    >
      {icon && <Icon name={icon} />}
      {children}
    </button>
  )
}

/** Only for close, search, more, add, copy link and attach. Everything else has a word beside its symbol. */
export function IconButton({ icon, name, ...rest }: ComponentProps<'button'> & { icon: string; name: string }) {
  return (
    <Tooltip text={name}>
      <button type="button" className="plain" aria-label={name} {...rest}>
        <Icon name={icon} />
      </button>
    </Tooltip>
  )
}
