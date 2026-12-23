import { Popover } from 'radix-ui'
import type { ReactNode } from 'react'
import { me } from '../../demo/tasks'
import { AppearanceSwitch } from '../../ui/Appearance'
import { Face } from '../../ui/small'

/** Title, the person on narrow screens, and the page's main button. */
export function PageHead({ title, children }: { title: string; children?: ReactNode }) {
  return (
    <div className="head">
      <h1>{title}</h1>
      <Popover.Root>
        <Popover.Trigger className="plain me" aria-label="Account and appearance">
          <Face name={me} />
        </Popover.Trigger>
        <Popover.Portal>
          <Popover.Content className="menu" aria-label="Account and appearance" align="end" sideOffset={6}>
            <div className="who">
              <Face name={me} />
              <strong>{me}</strong>
            </div>
            <p className="muted">Appearance</p>
            <AppearanceSwitch />
          </Popover.Content>
        </Popover.Portal>
      </Popover.Root>
      {children}
    </div>
  )
}
