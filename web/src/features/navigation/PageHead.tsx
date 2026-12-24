import { Popover } from 'radix-ui'
import type { ComponentProps, ReactNode } from 'react'
import { FormattedMessage, useIntl } from 'react-intl'
import { AppearanceSwitch } from '../../ui/Appearance'
import { buttonLooks, plainClass } from '../../ui/Button'
import { Icon } from '../../ui/Icon'
import { menuClass } from '../../ui/Menu'
import { usePageTitle } from '../../ui/usePageTitle'
import { Face } from '../../ui/small'

const headClass =
  'flex flex-wrap items-center gap-x-4 gap-y-3 ps-[calc(var(--margin-column)+var(--space-8))] pe-6 pt-6 pb-4 in-data-on-ground:px-4 in-data-on-ground:pt-4 in-data-on-ground:pb-3 max-medium:px-4 max-medium:pt-4 max-medium:pb-3 medium:@max-page-medium/page:ps-6 medium:@max-page-medium/page:pe-4 medium:@max-page-medium/page:has-[~[data-part]]:ps-[calc(5.75rem+var(--space-8))]'
const headButtonClass =
  'ms-auto floating:fixed floating:end-4 floating:bottom-[calc(4.5rem+env(safe-area-inset-bottom))] floating:z-4 floating:min-h-[3.25rem] floating:rounded-[1rem] floating:ps-[1.125rem] floating:pe-[1.25rem] floating:text-[1rem] floating:shadow-float'

/** The main button of a page: at the top right, on narrow screens at the bottom right. */
export const HeadButton = ({ icon, children, ...rest }: ComponentProps<'button'> & { icon?: string }) => (
  <button className={`${buttonLooks.main} ${headButtonClass}`} {...rest}>
    {icon && <Icon name={icon} className="text-[1rem] floating:text-[1.25rem]" />}
    {children}
  </button>
)

/** Title, the person and the appearance on narrow screens, and the page's main button. */
export function PageHead({ title, person, children }: { title: string; person: string; children?: ReactNode }) {
  const { formatMessage } = useIntl()
  usePageTitle(title)
  const name = formatMessage({ id: 'navigation.account' })
  return (
    <div className={headClass}>
      <h1 className="max-medium:in-data-on-ground:flex-1">{title}</h1>
      <Popover.Root>
        <Popover.Trigger
          className={`${plainClass} medium:hidden max-medium:ms-auto max-medium:size-[2.75rem] max-medium:*:size-[2rem] max-medium:*:text-[0.8125rem]`}
          aria-label={name}
        >
          <Face name={person} />
        </Popover.Trigger>
        <Popover.Portal>
          <Popover.Content className={menuClass} aria-label={name} align="end" sideOffset={6}>
            <div className="flex items-center gap-3 px-2 pt-2 pb-3">
              <Face name={person} />
              <strong>{person}</strong>
            </div>
            <p className="px-2 pb-2 text-muted">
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
