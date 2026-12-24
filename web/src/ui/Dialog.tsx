import { Dialog as Radix } from 'radix-ui'
import { useLayoutEffect, useRef, type ReactNode } from 'react'

type Props = {
  title: ReactNode
  open: boolean
  onClose: () => void
  /** Finds where the focus goes if the element that had it is gone, for example the entry of a menu. */
  returnTo?: () => HTMLElement | null
  wide?: boolean
  children: ReactNode
}

/** For what must be finished or left. Esc and a press beside it close it; the focus goes back to where it was. */
export function Dialog({ title, open, onClose, returnTo, wide, children }: Props) {
  const back = useRef<Element | null>(null)
  useLayoutEffect(() => {
    if (open) back.current = document.activeElement
  }, [open])
  return (
    <Radix.Root open={open} onOpenChange={next => next || onClose()}>
      <Radix.Portal>
        <Radix.Overlay className="veil" />
        <Radix.Content
          className={`dialog ${wide ? 'wide' : ''}`}
          aria-describedby={undefined}
          // A press on a message is no press beside the dialog.
          onInteractOutside={e => (e.target as Element).closest('.notes') && e.preventDefault()}
          onCloseAutoFocus={e => {
            e.preventDefault()
            const old = back.current
            const target = old instanceof HTMLElement && old.isConnected && old !== document.body ? old : returnTo?.()
            target?.focus({ preventScroll: true })
          }}
        >
          <Radix.Title>{title}</Radix.Title>
          {children}
        </Radix.Content>
      </Radix.Portal>
    </Radix.Root>
  )
}
