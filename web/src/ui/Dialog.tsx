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

const dialogClass =
  'fixed inset-0 z-11 m-auto h-fit max-h-[calc(100dvh-2rem)] w-[min(27rem,calc(100vw-2rem))] overflow-auto rounded-dialog bg-float p-6 shadow-float focus-visible:outline-none data-[state=closed]:animate-vanish data-[state=open]:animate-rise'
const wideClass =
  'fixed inset-0 z-11 m-auto h-fit max-h-[calc(100dvh-2rem)] w-[min(38rem,calc(100vw-2rem))] overflow-auto rounded-dialog bg-float p-4 shadow-float focus-visible:outline-none data-[state=closed]:animate-vanish data-[state=open]:animate-rise max-medium:inset-[auto_0_0] max-medium:m-0 max-medium:w-full max-medium:max-w-none max-medium:rounded-[20px_20px_0_0] max-medium:pb-[max(var(--space-4),env(safe-area-inset-bottom))] max-medium:data-[state=closed]:animate-to-below max-medium:data-[state=open]:animate-from-below'

/** The buttons at the end of a form or a dialog. */
export const endsClass =
  'mt-6 flex justify-end gap-2 *:min-h-[2.25rem] *:px-4 in-data-wide:mt-4 in-data-wide:border-bs in-data-wide:border-line in-data-wide:pt-4'

/** For what must be finished or left. Esc and a press beside it close it; the focus goes back to where it was. */
export function Dialog({ title, open, onClose, returnTo, wide, children }: Props) {
  const back = useRef<Element | null>(null)
  useLayoutEffect(() => {
    if (open) back.current = document.activeElement
  }, [open])
  return (
    <Radix.Root open={open} onOpenChange={next => next || onClose()}>
      <Radix.Portal>
        <Radix.Overlay className="fixed inset-0 z-10 bg-veil/42 data-[state=closed]:animate-vanish data-[state=open]:animate-appear" />
        <Radix.Content
          className={wide ? wideClass : dialogClass}
          data-wide={wide || undefined}
          aria-describedby={undefined}
          // A press on a message is no press beside the dialog.
          onInteractOutside={e => (e.target as Element).closest('[data-messages]') && e.preventDefault()}
          onCloseAutoFocus={e => {
            e.preventDefault()
            const old = back.current
            const target = old instanceof HTMLElement && old.isConnected && old !== document.body ? old : returnTo?.()
            target?.focus({ preventScroll: true })
          }}
        >
          <Radix.Title className={wide ? 'px-2 pt-1 text-interface tracking-[0]' : undefined}>{title}</Radix.Title>
          {children}
        </Radix.Content>
      </Radix.Portal>
    </Radix.Root>
  )
}
