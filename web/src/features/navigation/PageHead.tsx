import { Link, type LinkProps } from '@tanstack/react-router'
import { Popover } from 'radix-ui'
import { useState, type ComponentProps, type ReactNode } from 'react'
import { FormattedMessage, useIntl } from 'react-intl'
import { AppearanceSwitch } from '../../ui/Appearance'
import { buttonLooks, plainClass } from '../../ui/Button'
import { Icon } from '../../ui/Icon'
import { menuClass } from '../../ui/menuLooks'
import { usePageTitle } from '../../ui/usePageTitle'
import { Face } from '../../ui/small'

const headClass =
  'flex flex-wrap items-center gap-x-4 gap-y-3 ps-[calc(var(--margin-column)+var(--space-8))] pe-6 pt-6 pb-4 in-data-on-ground:px-4 in-data-on-ground:pt-4 in-data-on-ground:pb-3 max-medium:px-4 max-medium:pt-4 max-medium:pb-3 medium:@max-page-medium/page:ps-6 medium:@max-page-medium/page:pe-4 medium:@max-page-medium/page:has-[~[data-part]]:ps-[calc(5.75rem+var(--space-8))]'
const headButtonClass =
  'ms-auto floating:fixed floating:end-4 floating:bottom-[calc(4.5rem+env(safe-area-inset-bottom))] floating:z-4 floating:min-h-[3.25rem] floating:rounded-[1rem] floating:ps-[1.125rem] floating:pe-[1.25rem] floating:text-[1rem] floating:shadow-float'

/** The main button of a page: at the top right, on narrow screens at the bottom right. */
export const HeadButton = ({ icon, working, children, ...rest }: ComponentProps<'button'> & { icon?: string; working?: boolean }) => (
  <button className={`${buttonLooks.main} ${headButtonClass}`} aria-busy={working || undefined} {...rest}>
    {icon && <Icon name={icon} className="text-[1rem] floating:text-[1.25rem]" />}
    {children}
  </button>
)

/** Pages that belong together, such as the settings of a project. On narrow screens they have a line of their own. */
export const Views = ({ name, children }: { name: string; children: ReactNode }) => (
  <nav aria-label={name} className="ms-auto flex max-w-full flex-wrap gap-[2px] [&+button]:ms-0 max-medium:order-last max-medium:-mx-3 max-medium:basis-full">
    {children}
  </nav>
)

export const View = ({ icon, children, ...to }: { icon?: string; children: ReactNode } & Pick<LinkProps, 'to' | 'params' | 'search'>) => (
  <Link
    {...to}
    className="inline-flex min-h-control-list min-w-0 items-center gap-[0.375rem] rounded-control px-3 font-[500] wrap-anywhere text-muted no-underline [transition:color_var(--time-quick)] hover:text-ink aria-[current]:bg-ink/8 aria-[current]:text-ink max-medium:min-h-[2.5rem]"
    // Two views of the same page differ only in what stands behind the question mark.
    activeOptions={{ exact: true, includeSearch: !!to.search }}
  >
    {icon && <Icon name={icon} />}
    {children}
  </Link>
)

/** What a button opens beside it: more than a menu may hold, such as links and the appearance. */
export function Panel({ name, trigger, align, children }: { name: string; trigger: ReactNode; align?: 'start' | 'end'; children: ReactNode }) {
  const [open, setOpen] = useState(false)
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

/** Title, the person and the appearance on narrow screens, and the page's main button. `links` are the places of the person. */
export function PageHead({ title, person, links, children }: { title: string; person: string; links?: ReactNode; children?: ReactNode }) {
  const { formatMessage } = useIntl()
  usePageTitle(title)
  const name = formatMessage({ id: 'navigation.account' })
  return (
    <div className={headClass}>
      <h1 className="min-w-0 wrap-anywhere max-medium:in-data-on-ground:flex-1">{title}</h1>
      <Panel
        name={name}
        align="end"
        trigger={
          <button
            className={`${plainClass} medium:hidden max-medium:ms-auto max-medium:size-[2.75rem] max-medium:*:size-[2rem] max-medium:*:text-[0.8125rem]`}
            aria-label={name}
          >
            <Face name={person} />
          </button>
        }
      >
        <div className="flex items-center gap-3 px-2 pt-2 pb-3">
          <Face name={person} />
          <strong className="min-w-0">{person}</strong>
        </div>
        {links}
        <p className="px-2 pb-2 text-muted">
          <FormattedMessage id="appearance.name" />
        </p>
        <AppearanceSwitch />
      </Panel>
      {children}
    </div>
  )
}
