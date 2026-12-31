import { cloneElement, useState, type ComponentProps, type ComponentType, type ReactElement } from 'react'
import { FormattedMessage } from 'react-intl'
import { complain } from './messages'

type Opened = { trigger: ReactElement; isOpenAtFirst?: boolean }

/**
 * A button with a menu or a panel whose script comes with the first press, or already when the pointer or the focus is on
 * the button. Together these scripts are a tenth of a page, and most of the buttons are never pressed.
 */
export function opens<Props extends Opened>(script: () => Promise<ComponentType<Props>>, what: 'menu' | 'dialog' = 'menu') {
  return function Opens(props: Omit<Props, 'isOpenAtFirst'>) {
    const [Loaded, setLoaded] = useState<ComponentType<Props>>()
    if (Loaded) return <Loaded {...(props as Props)} isOpenAtFirst />
    const early = () => void script().catch(() => {}) // a press asks again
    return cloneElement(props.trigger as ReactElement<ComponentProps<'button'>>, {
      'aria-haspopup': what,
      'aria-expanded': false,
      onPointerEnter: early,
      onFocus: early,
      onClick: () =>
        void script().then(
          loaded => setLoaded(() => loaded),
          () => complain(<FormattedMessage id="fault.dialog" />),
        ),
    })
  }
}
