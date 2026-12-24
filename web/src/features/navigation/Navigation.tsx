import { Link, useLocation, type LinkProps } from '@tanstack/react-router'
import { useLayoutEffect, useRef, type ReactNode } from 'react'
import { useIntl } from 'react-intl'
import { AppearanceSwitch } from '../../ui/Appearance'
import { isCalm } from '../../ui/Glide'
import { Icon } from '../../ui/Icon'
import { Tooltip } from '../../ui/Tooltip'

export const Sign = () => <img className="sign" src="/sign.svg" alt="" />

/** A place one can go to. Where only its symbol has room, the tooltip says the name. */
export function Entry({ icon, name, ...to }: { icon: string; name: string } & Pick<LinkProps, 'to' | 'params'>) {
  return (
    <Tooltip text={name} className="of-spine" side="right">
      <Link {...to} aria-label={name} viewTransition={!isCalm()} activeOptions={{ exact: true, includeSearch: false }}>
        <span className="duo">
          <Icon name={icon} />
          <Icon name={`${icon}-fill`} />
        </span>
        <span>{name}</span>
      </Link>
    </Tooltip>
  )
}

/** At the left with words, narrower as symbols, and on narrow screens a bar at the bottom. `children` are entries and headings. */
export function Navigation({ place, inert, children }: { place: string; inert?: boolean; children: ReactNode }) {
  const { formatMessage } = useIntl()
  const nav = useRef<HTMLElement>(null)
  const { pathname } = useLocation()
  // The light field lies behind the present page and travels when that changes.
  useLayoutEffect(() => {
    const putThumb = () => {
      const here = nav.current!.querySelector<HTMLElement>('[aria-current]')
      const thumb = nav.current!.querySelector<HTMLElement>('.thumb')!
      thumb.hidden = !here
      if (!here) return
      thumb.style.setProperty('--y', `${here.offsetTop}px`)
      thumb.style.setProperty('--x', String([...nav.current!.querySelectorAll('a')].indexOf(here as HTMLAnchorElement)))
    }
    putThumb()
    addEventListener('resize', putThumb)
    return () => removeEventListener('resize', putThumb)
  }, [pathname])
  return (
    <nav className="spine" aria-label={formatMessage({ id: 'navigation.main' })} ref={nav} inert={inert}>
      <span className="thumb" />
      <div className="place">
        <Sign />
        <span>{place}</span>
      </div>
      {children}
      <span className="last" />
      <AppearanceSwitch />
    </nav>
  )
}
