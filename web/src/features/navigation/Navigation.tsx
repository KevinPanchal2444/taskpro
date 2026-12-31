import { Link, type LinkProps } from '@tanstack/react-router'
import { useLayoutEffect, useRef, type ReactNode } from 'react'
import { useIntl } from 'react-intl'
import { AppearanceSwitch } from '../../ui/Appearance'
import { isCalm } from '../../ui/Glide'
import { Icon } from '../../ui/Icon'
import { Tooltip } from '../../ui/Tooltip'

export const Sign = () => <img className="size-[1.75rem]" src="/sign.svg" alt="" />

const spineClass =
  'relative flex flex-col gap-[2px] overflow-auto px-3 py-2 text-on-spine [view-transition-name:spine] in-data-turning:[view-transition-name:none] max-wide:px-[0.625rem] max-medium:row-2 max-medium:flex-row max-medium:gap-0 max-medium:overflow-visible max-medium:border-bs max-medium:border-line max-medium:bg-sheet max-medium:px-[0.5rem] max-medium:pt-[0.25rem] max-medium:pb-[max(0.25rem,env(safe-area-inset-bottom))]'
// On narrow screens the field is a small one behind the symbol.
const thumbClass =
  "absolute inset-x-3 top-0 h-[2.125rem] rounded-control bg-spine-here shadow-card transition-[translate] duration-move ease-arrive [translate:0_var(--y,0)] max-wide:inset-x-[0.625rem] max-medium:start-[0.5rem] max-medium:end-auto max-medium:top-[0.25rem] max-medium:h-[1.875rem] max-medium:w-[calc((100%-1rem)/var(--n))] max-medium:bg-transparent max-medium:shadow-none max-medium:[translate:calc(var(--x,0)*100%)] max-medium:before:absolute max-medium:before:inset-0 max-medium:before:m-auto max-medium:before:w-[3.75rem] max-medium:before:rounded-[1rem] max-medium:before:bg-selected max-medium:before:content-['']"
const entryClass =
  'group relative flex min-h-[2.125rem] items-center gap-3 rounded-control ps-[0.625rem] pe-2 text-inherit no-underline [transition:background_var(--time-quick)] aria-[current]:font-[620] medium:not-aria-[current]:hover:bg-ink/6 max-wide:justify-center max-wide:px-0 max-medium:min-h-[3.25rem] max-medium:min-w-0 max-medium:flex-1 max-medium:flex-col max-medium:gap-[2px] max-medium:px-[0.125rem] max-medium:text-[0.75rem] max-medium:leading-[0.875rem] max-medium:text-muted max-medium:aria-[current]:text-ink'

// Where only the symbol has room, it lies on the corner of that.
const countClass =
  "ms-auto text-spine-muted tabular-nums before:content-[attr(data-count)] max-wide:absolute max-wide:start-[calc(50%+0.375rem)] max-wide:top-[0.1875rem] max-wide:grid max-wide:h-[1.0625rem] max-wide:min-w-[1.0625rem] max-wide:place-items-center max-wide:rounded-full max-wide:bg-ink max-wide:px-[0.25rem] max-wide:text-[0.6875rem] max-wide:leading-[1] max-wide:font-[620] max-wide:text-sheet"

/** A place one can go to. Where only its symbol has room, the tooltip says the name. */
export function Entry({ icon, letters, name, count, label = name, isHere, ...to }: { icon: string; /** Instead of the symbol where only that has room. */ letters?: string; name: string; /** Something new, such as "3". The label says it in words. */ count?: string; label?: string; /** Also on pages below it. */ isHere?: boolean } & Pick<LinkProps, 'to' | 'params'>) {
  return (
    <Tooltip text={name} className="hidden medium:max-wide:block" side="right">
      <Link {...to} className={entryClass} aria-label={label} aria-current={isHere || undefined} viewTransition={!isCalm()} activeOptions={{ exact: true, includeSearch: false }}>
        {/* A picture and no text, because the name of the link does not contain it. */}
        {letters && <span aria-hidden="true" data-letters={letters} className="hidden text-[0.75rem] font-[620] font-stretch-92% before:content-[attr(data-letters)] medium:max-wide:block" />}
        <span className={`grid *:[grid-area:1/1] *:transition-opacity *:duration-quick ${letters ? 'medium:max-wide:hidden' : ''}`}>
          <Icon name={icon} className="text-[1.125rem] group-aria-[current]:opacity-0 max-medium:text-[1.5rem]" />
          <Icon name={`${icon}-fill`} className="text-[1.125rem] opacity-0 group-aria-[current]:opacity-100 max-medium:text-[1.5rem]" />
        </span>
        <span className="min-w-0 truncate max-wide:hidden max-medium:block max-medium:max-w-full" title={name}>
          {name}
        </span>
        {count && <span aria-hidden="true" data-count={count} className={countClass} />}
      </Link>
    </Tooltip>
  )
}

/** Something that opens over the page instead of leading to another one. On narrow screens it is the last in the bar. */
export function EntryButton({ icon, name, hint, onClick }: { icon: string; name: string; /** The keys that do the same. */ hint: string; onClick: () => void }) {
  return (
    <Tooltip text={name} className="hidden medium:max-wide:block" side="right">
      <button type="button" className={`${entryClass} w-full max-medium:order-last max-medium:w-auto`} aria-label={name} aria-haspopup="dialog" aria-keyshortcuts="Control+K" data-entry="" onClick={onClick}>
        <Icon name={icon} className="text-[1.125rem] max-medium:text-[1.5rem]" />
        <span className="min-w-0 truncate max-wide:hidden max-medium:block">{name}</span>
        {/* A picture and no text, because the name of the button does not contain it. */}
        <span aria-hidden="true" data-hint={hint} className="ms-auto text-small text-spine-muted before:content-[attr(data-hint)] max-wide:hidden" />
      </button>
    </Tooltip>
  )
}

/** Above a group of entries. */
export const EntryHeading = ({ children }: { children: ReactNode }) => (
  <h2 className="px-[0.625rem] pt-6 pb-[0.375rem] text-small font-[400] tracking-[0] text-spine-muted max-wide:hidden">{children}</h2>
)

/** At the left with words, narrower as symbols, and on narrow screens a bar at the bottom. `children` are entries and headings. */
export function Navigation({ place, person, inert, children }: { place: ReactNode; person?: ReactNode; inert?: boolean; children: ReactNode }) {
  const { formatMessage } = useIntl()
  const nav = useRef<HTMLElement>(null)
  // The light field lies behind the present page and travels when that changes, or when entries come before it.
  useLayoutEffect(() => {
    const putThumb = () => {
      const here = nav.current!.querySelector<HTMLElement>('[aria-current]')
      const thumb = nav.current!.querySelector<HTMLElement>(':scope > :first-child')!
      thumb.hidden = !here
      if (!here) return
      thumb.style.setProperty('--y', `${here.offsetTop}px`)
      const places = [...nav.current!.querySelectorAll('a'), ...nav.current!.querySelectorAll('[data-entry]')]
      thumb.style.setProperty('--x', String(places.indexOf(here)))
      thumb.style.setProperty('--n', String(places.length))
    }
    // Not with the window alone: what stands above gets its new size a moment later.
    const sizes = new ResizeObserver(putThumb)
    const watch = () => {
      putThumb()
      for (const child of nav.current!.children) sizes.observe(child)
    }
    watch()
    const watcher = new MutationObserver(watch)
    watcher.observe(nav.current!, { childList: true, subtree: true, attributeFilter: ['aria-current'] })
    return () => {
      watcher.disconnect()
      sizes.disconnect()
    }
  }, [])
  return (
    <nav data-spine="" className={spineClass} aria-label={formatMessage({ id: 'navigation.main' })} ref={nav} inert={inert}>
      <span className={thumbClass} />
      {typeof place !== 'string' ? (
        place
      ) : (
        <div className="flex items-center gap-3 px-2 pt-1 pb-4 font-[620] max-wide:px-[0.5rem] max-wide:pt-0 max-medium:hidden">
          <Sign />
          <span className="max-wide:hidden">{place}</span>
        </div>
      )}
      {children}
      <span className="mt-auto max-medium:hidden" />
      {person}
      <AppearanceSwitch />
    </nav>
  )
}
