import { Component, createRef, type ReactNode } from 'react'
import { flushSync } from 'react-dom'

const calm = matchMedia('(prefers-reduced-motion: reduce)')
export const isCalm = () => calm.matches
const token = (name: string) => getComputedStyle(document.documentElement).getPropertyValue(name).trim()
export const timing = (time: 'quick' | 'move', curve = 'arrive') => ({
  duration: parseFloat(token(`--time-${time}`)) || 1,
  easing: token(`--curve-${curve}`) || 'ease',
})

type Place = { rect: DOMRect; parent: Element | null }
let still = false

/** Makes a change without gliding, for keys: whoever types is faster than any movement. */
export function withoutGliding(change: () => void) {
  still = true
  flushSync(change)
  still = false
}

/** Whatever has a `data-glide` and stands somewhere else after a change glides there from where it was. */
export class Glide extends Component<{ children: ReactNode }> {
  root = createRef<HTMLDivElement>()

  measure() {
    const all = this.root.current?.querySelectorAll<HTMLElement>('[data-glide]') ?? []
    return new Map([...all].map(e => [e.dataset.glide!, { rect: e.getBoundingClientRect(), parent: e.parentElement }]))
  }

  override getSnapshotBeforeUpdate() {
    return still || calm.matches ? null : this.measure()
  }

  override componentDidUpdate(_props: unknown, _state: unknown, before: Map<string, Place> | null) {
    if (!before) return
    const all = [...this.root.current!.querySelectorAll<HTMLElement>('[data-glide]:not([data-slot])')]
    for (const e of all) for (const a of e.getAnimations()) if (a.id === 'glide') a.cancel()
    const after = all.map(e => [e, before.get(e.dataset.glide!), e.getBoundingClientRect()] as const)
    const time = { ...timing('move'), id: 'glide' }
    const seen = (rect: DOMRect) => rect.bottom > 0 && rect.top < innerHeight && rect.right > 0 && rect.left < innerWidth
    for (const [e, was, now] of after) {
      if (!seen(now) && !(was && seen(was.rect))) continue
      if (!was) e.animate({ opacity: [0, 1], scale: [0.97, 1] }, time)
      else if (was.parent !== e.parentElement) fly(e, was.rect)
      else if (was.rect.x !== now.x || was.rect.y !== now.y) e.animate({ translate: [`${was.rect.x - now.x}px ${was.rect.y - now.y}px`, '0 0'] }, time)
    }
  }

  override render() {
    return (
      <div ref={this.root} className="contents">
        {this.props.children}
      </div>
    )
  }
}

/** A copy of the element that lies above everything, because lists cut off what leaves them. */
export function lift(element: HTMLElement) {
  const { x, y, width, height } = element.getBoundingClientRect()
  const copy = element.cloneNode(true) as HTMLElement
  copy.dataset.held = ''
  copy.inert = true
  for (const name of ['data-glide', 'data-card', 'data-landing', 'tabindex']) copy.removeAttribute(name)
  Object.assign(copy.style, { left: `${x}px`, top: `${y}px`, width: `${width}px`, height: `${height}px` })
  document.body.append(copy)
  return copy
}

/** The copy flies from `from` to the element. Its place is marked until it arrives. */
export function fly(element: HTMLElement, from: DOMRect) {
  if (calm.matches) return
  element.scrollIntoView({ block: 'nearest', inline: 'nearest' })
  const copy = lift(element)
  const to = element.getBoundingClientRect()
  element.dataset.landing = ''
  const land = () => {
    copy.remove()
    delete element.dataset.landing
  }
  copy.animate({ translate: [`${from.x - to.x}px ${from.y - to.y}px`, '0 0'] }, timing('move')).finished.then(land, land)
}
