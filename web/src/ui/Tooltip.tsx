import { Tooltip as Radix } from 'radix-ui'
import type { ReactNode } from 'react'

/** Repeats the name of a symbol for those who see. Never the only place of a fact. */
export function Tooltip({ text, className = '', side, children }: { text: string; className?: string; side?: 'right'; children: ReactNode }) {
  return (
    <Radix.Provider delayDuration={500}>
      <Radix.Root>
        <Radix.Trigger asChild>{children}</Radix.Trigger>
        <Radix.Portal>
          {/* Hidden from screen readers, because the element itself has this name. */}
          <Radix.Content
            className={`z-13 rounded-control bg-ink px-2 py-1 text-small text-sheet shadow-float ${className}`}
            side={side}
            sideOffset={6}
            collisionPadding={8}
            aria-hidden
          >
            {text}
          </Radix.Content>
        </Radix.Portal>
      </Radix.Root>
    </Radix.Provider>
  )
}
