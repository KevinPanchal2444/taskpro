import { Link, useLocation, type LinkProps } from '@tanstack/react-router'
import { useLayoutEffect, useRef } from 'react'
import { projects } from '../../demo/tasks'
import { AppearanceSwitch } from '../../ui/Appearance'
import { isCalm } from '../../ui/Glide'
import { Icon } from '../../ui/Icon'

export const Sign = () => <img className="sign" src="/sign.svg" alt="" />

function Entry({ icon, name, ...to }: { icon: string; name: string } & Pick<LinkProps, 'to' | 'params'>) {
  return (
    <Link {...to} aria-label={name} title={name} viewTransition={!isCalm()} activeOptions={{ exact: true, includeSearch: false }}>
      <span className="duo">
        <Icon name={icon} />
        <Icon name={`${icon}-fill`} />
      </span>
      <span>{name}</span>
    </Link>
  )
}

export function Navigation({ inert }: { inert: boolean }) {
  const nav = useRef<HTMLElement>(null)
  const { pathname } = useLocation()
  // The light field lies behind the present page and travels when that changes.
  useLayoutEffect(() => {
    const place = () => {
      const here = nav.current!.querySelector<HTMLElement>('[aria-current]')
      const thumb = nav.current!.querySelector<HTMLElement>('.thumb')!
      thumb.hidden = !here
      if (!here) return
      thumb.style.setProperty('--y', `${here.offsetTop}px`)
      thumb.style.setProperty('--x', String([...nav.current!.querySelectorAll('a')].indexOf(here as HTMLAnchorElement)))
    }
    place()
    addEventListener('resize', place)
    return () => removeEventListener('resize', place)
  }, [pathname])
  return (
    <nav className="spine" aria-label="Main" ref={nav} inert={inert}>
      <span className="thumb" />
      <div className="place">
        <Sign />
        <span>Riverside depot</span>
      </div>
      <Entry icon="check-square" name="My work" to="/w/$slug" params={{ slug: 'depot' }} />
      <h2>Projects</h2>
      {Object.entries(projects).map(([project, name]) => (
        <Entry key={project} icon="folder-simple" name={name} to="/w/$slug/p/$project" params={{ slug: 'depot', project }} />
      ))}
      <h2>Workspace</h2>
      <Entry icon="users-three" name="People" to="/w/$slug/settings/people" params={{ slug: 'depot' }} />
      <span className="last" />
      <AppearanceSwitch />
    </nav>
  )
}
