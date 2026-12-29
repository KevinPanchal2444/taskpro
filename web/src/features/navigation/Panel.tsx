import { Popover } from 'radix-ui'
import { useState, type ReactElement, type ReactNode } from 'react'
import { menuClass } from '../../ui/menuLooks'

/** What a button opens beside it: more than a menu may hold, such as links and the appearance. */
export function Panel({ name, trigger, align, isOpenAtFirst = false, children }: { name: string; trigger: ReactElement; align?: 'start' | 'end'; isOpenAtFirst?: boolean; children: ReactNode }) {
  const [open, setOpen] = useState(isOpenAtFirst)
  return (
    <Popover.Root open={open} onOpenChange={setOpen}>
      <Popover.Trigger asChild>{trigger}</Popover.Trigger>
      <Popover.Portal>
        <Popover.Content
          className={menuClass}
          aria-label={name}
          align={align}
          sideOffset={6}
          collisionPadding={8}
          onClick={e => (e.target as Element).closest('a') && setOpen(false)}
        >
          {children}
        </Popover.Content>
      </Popover.Portal>
    </Popover.Root>
  )
}
