import { Popover } from 'radix-ui'
import type { ReactNode } from 'react'
import { FormattedMessage, useIntl } from 'react-intl'
import { AppearanceSwitch } from '../../ui/Appearance'
import { Face } from '../../ui/small'

/** Title, the person and the appearance on narrow screens, and the page's main button. */
export function PageHead({ title, person, children }: { title: ReactNode; person: string; children?: ReactNode }) {
  const { formatMessage } = useIntl()
  const name = formatMessage({ id: 'navigation.account' })
  return (
    <div className="head">
      <h1>{title}</h1>
      <Popover.Root>
        <Popover.Trigger className="plain me" aria-label={name}>
          <Face name={person} />
        </Popover.Trigger>
        <Popover.Portal>
          <Popover.Content className="menu" aria-label={name} align="end" sideOffset={6}>
            <div className="who">
              <Face name={person} />
              <strong>{person}</strong>
            </div>
            <p className="muted">
              <FormattedMessage id="appearance.name" />
            </p>
            <AppearanceSwitch />
          </Popover.Content>
        </Popover.Portal>
      </Popover.Root>
      {children}
    </div>
  )
}
