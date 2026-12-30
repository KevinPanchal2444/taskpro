import { useId, type CSSProperties } from 'react'
import { flushSync } from 'react-dom'
import { useIntl } from 'react-intl'
import { isCalm } from './Glide'
import { Icon } from './Icon'
import { createStore } from './store'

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
export function chooseAppearance(next: Appearance) {
  const isDark = (value: Appearance) => value === 'dark' || (value === 'system' && dark.matches)
  const same = isDark(next) === isDark(chosen.get())
  // The navigation and the account each have a switch; one of them is hidden.
  const from = [...document.querySelectorAll(`[role="radiogroup"] [value="${next}"]`)].map(b => b.getBoundingClientRect()).find(r => r.width > 0)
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

// In the navigation the three stand below each other where only symbols have room.
const switchClass =
  "relative grid grid-cols-[repeat(3,1fr)] rounded-[10px] bg-ink/7 p-[3px] before:absolute before:inset-y-[3px] before:start-[3px] before:w-[calc((100%-6px)/3)] before:rounded-[7px] before:bg-spine-here before:shadow-card before:transition-[translate] before:duration-move before:ease-arrive before:content-[''] before:[translate:calc(var(--at)*100%)] in-[[role=dialog]]:mx-1 in-[[role=dialog]]:mb-1 in-[nav]:mt-2 in-[nav]:shrink-0 max-wide:in-[nav]:grid-cols-[1fr] max-wide:in-[nav]:before:inset-y-[3px_auto] max-wide:in-[nav]:before:h-[calc((100%-6px)/3)] max-wide:in-[nav]:before:w-[calc(100%-6px)] max-wide:in-[nav]:before:[translate:0_calc(var(--at)*100%)] max-medium:in-[nav]:hidden"

export function AppearanceSwitch() {
  const now = chosen.use()
  const { formatMessage } = useIntl()
  const name = useId() // the navigation and the account each have a switch
  return (
    <div role="radiogroup" className={switchClass} aria-label={formatMessage({ id: 'appearance.name' })} style={{ '--at': choices.findIndex(c => c.id === now) } as CSSProperties}>
      {choices.map(c => (
        <label
          key={c.id}
          className="relative grid min-h-[1.75rem] place-items-center rounded-[7px] text-muted [transition:color_var(--time-quick),scale_var(--time-press)] active:scale-97 has-checked:text-ink max-medium:in-[[role=dialog]]:min-h-[2.75rem]"
          title={formatMessage({ id: c.name })}
        >
          {/* It lies over the symbol, so that its frame shows where the focus is. */}
          <input
            type="radio"
            name={name}
            value={c.id}
            checked={now === c.id}
            onChange={() => chooseAppearance(c.id)}
            aria-label={formatMessage({ id: c.name })}
            className="absolute inset-0 m-0 size-full appearance-none rounded-[7px]"
          />
          <Icon name={now === c.id ? `${c.icon}-fill` : c.icon} />
        </label>
      ))}
    </div>
  )
}
