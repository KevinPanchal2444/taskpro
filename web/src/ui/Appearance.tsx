import { RadioGroup } from 'radix-ui'
import { flushSync } from 'react-dom'
import { useIntl } from 'react-intl'
import { isCalm } from './Glide'
import { Icon } from './Icon'
import { createStore } from './store'
import type { CSSProperties } from 'react'

const choices = [
  { id: 'system', icon: 'desktop', name: 'appearance.system' },
  { id: 'light', icon: 'sun', name: 'appearance.light' },
  { id: 'dark', icon: 'moon', name: 'appearance.dark' },
] as const
type Appearance = (typeof choices)[number]['id']

const root = document.documentElement
const dark = matchMedia('(prefers-color-scheme: dark)')
const key = 'taskpro-appearance' // public/appearance.js reads it before the first drawing
const known = (value: string | null | undefined): Appearance => (value === 'light' || value === 'dark' ? value : 'system')
const chosen = createStore(known(root.dataset.theme))

function apply(next: Appearance) {
  if (next === 'system') delete root.dataset.theme
  else root.dataset.theme = next
  flushSync(() => chosen.set(() => next))
}

addEventListener('storage', e => {
  if (e.key === key) apply(known(e.newValue))
})

/** The new colours open as a circle from the button that was pressed. */
function choose(next: Appearance) {
  const isDark = (value: Appearance) => value === 'dark' || (value === 'system' && dark.matches)
  const same = isDark(next) === isDark(chosen.get())
  // The navigation and the account each have a switch; one of them is hidden.
  const from = [...document.querySelectorAll(`.three [value="${next}"]`)].map(b => b.getBoundingClientRect()).find(r => r.width > 0)
  const change = () => {
    apply(next)
    try {
      localStorage.setItem(key, next)
    } catch {
      // Without storage the choice lasts until the page is left.
    }
  }
  if (same || !from || isCalm() || !document.startViewTransition) return change()
  const x = from.left + from.width / 2
  const y = from.top + from.height / 2
  const radius = Math.hypot(Math.max(x, innerWidth - x), Math.max(y, innerHeight - y))
  root.dataset.turning = ''
  const turn = document.startViewTransition(change)
  const styles = getComputedStyle(root)
  turn.ready.then(
    () =>
      root.animate(
        { clipPath: [`circle(0 at ${x}px ${y}px)`, `circle(${radius}px at ${x}px ${y}px)`] },
        {
          duration: parseFloat(styles.getPropertyValue('--time-reveal')),
          easing: styles.getPropertyValue('--curve-travel'),
          pseudoElement: '::view-transition-new(root)',
        },
      ),
    () => {},
  )
  turn.finished.finally(() => delete root.dataset.turning)
}

export function AppearanceSwitch() {
  const now = chosen.use()
  const { formatMessage } = useIntl()
  return (
    <RadioGroup.Root
      className="three"
      aria-label={formatMessage({ id: 'appearance.name' })}
      value={now}
      onValueChange={value => choose(known(value))}
      style={{ '--at': choices.findIndex(c => c.id === now) } as CSSProperties}
    >
      {choices.map(c => (
        <RadioGroup.Item key={c.id} value={c.id} aria-label={formatMessage({ id: c.name })} title={formatMessage({ id: c.name })}>
          <Icon name={now === c.id ? `${c.icon}-fill` : c.icon} />
        </RadioGroup.Item>
      ))}
    </RadioGroup.Root>
  )
}
