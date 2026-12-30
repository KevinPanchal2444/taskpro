import { useEffect, useState, type MouseEvent, type ReactNode } from 'react'
import { useIntl } from 'react-intl'
import { IconButton } from './Button'
import { Icon } from './Icon'
import { createStore } from './store'

type Message = { id: number; text: ReactNode; isFault?: boolean; action?: { name: ReactNode; run: () => void }; leaving?: boolean }
const messages = createStore<Message[]>([])
const spoken = createStore({ id: 0, text: '' })
let last = 0

function show(message: Omit<Message, 'id'>) {
  hide(m => !m.isFault === !message.isFault)
  messages.set(all => [...all, { id: ++last, ...message }])
}

/** One short message at a time, at the bottom. A new one replaces the old one. */
export const say = (text: ReactNode, action?: Message['action']) => show({ text, action })

/** Something failed. It stays until it is closed or something else fails; other messages stand beside it. */
export const complain = (text: ReactNode) => show({ text, isFault: true })

/** Only for screen readers. The number makes the same words a new text, which is read again. */
export const announce = (text: string) => spoken.set(old => ({ id: old.id + 1, text }))

function hide(which: (message: Message) => boolean) {
  messages.set(all => all.map(m => (which(m) ? { ...m, leaving: true } : m)))
  setTimeout(() => messages.set(all => all.filter(m => !m.leaving)), 200)
}

/** Where the focus was before it came to a message. */
let before: Element | null = null
const area = () => document.querySelector<HTMLElement>('[data-messages]')

function leave() {
  const places = [before, ...document.querySelectorAll('[role="dialog"], main')]
  const back = places.find(p => p instanceof HTMLElement && p.isConnected && p !== document.body)
  ;(back as HTMLElement | undefined)?.focus({ preventScroll: true })
}

/** F6 goes to the message and back. An open dialog holds the focus inside, so it must not hear of it. */
function useWayWithKeys() {
  useEffect(() => {
    const isInside = (e: EventTarget | null) => e instanceof Node && !!area()?.contains(e)
    const press = (e: KeyboardEvent) => {
      if (e.key !== 'F6') return
      const note = area()?.querySelector<HTMLElement>('[data-note]:not([inert])')
      if (!note) return
      e.preventDefault()
      if (isInside(document.activeElement)) leave()
      else note.focus()
    }
    const quiet = (e: FocusEvent) => isInside(e.type === 'focusin' ? e.target : e.relatedTarget) && e.stopPropagation()
    addEventListener('keydown', press)
    // Radix listens at the document, React below the body.
    document.body.addEventListener('focusin', quiet)
    document.body.addEventListener('focusout', quiet)
    return () => {
      removeEventListener('keydown', press)
      document.body.removeEventListener('focusin', quiet)
      document.body.removeEventListener('focusout', quiet)
    }
  }, [])
}

export function Messages() {
  const all = messages.use()
  const { id, text } = spoken.use()
  useWayWithKeys()
  const notes = (areFaults: boolean) => all.filter(m => !m.isFault === !areFaults).map(m => <Note key={m.id} message={m} />)
  return (
    <>
      <div
        className="pointer-events-none fixed inset-x-0 bottom-6 z-14 grid print:hidden *:grid *:place-items-center max-medium:inset-x-3 max-medium:bottom-[calc(8.5rem+env(safe-area-inset-bottom))] max-medium:[[data-task-open]~&]:bottom-[5.5rem] medium:[:root:has([data-comment-line])_&]:bottom-[6rem] [:root:has([data-comment-line=writing])_&]:top-3 [:root:has([data-comment-line=writing])_&]:bottom-auto!"
        data-messages
        onFocus={e => {
          if (!e.currentTarget.contains(e.relatedTarget)) before = e.relatedTarget
        }}
      >
        {/* Two areas, so that a new message does not read out an old fault again. `aria-live` although the role says it,
            because an open dialog hides everything from screen readers that does not have it. */}
        <div role="status" aria-live="polite">
          {notes(false)}
        </div>
        <div role="alert" aria-live="assertive">
          {notes(true)}
        </div>
      </div>
      <div className="sr-only" aria-live="polite">
        <p key={id}>{text}</p>
      </div>
    </>
  )
}

const noteClass =
  'pointer-events-auto [grid-area:1/1] flex min-h-[2.75rem] items-center gap-4 rounded-float bg-ink ps-4 text-sheet shadow-float focus-visible:outline-marker max-medium:min-h-[3rem] max-medium:w-full starting:translate-y-[1.25rem] starting:scale-96 starting:opacity-0'
const stayClass = '[transition:opacity_var(--time-move),translate_var(--time-panel)_var(--curve-panel),scale_var(--time-panel)_var(--curve-panel)]'
const leaveClass =
  'translate-y-[0.5rem] scale-98 opacity-0 [transition:opacity_var(--time-quick),translate_var(--time-quick)_var(--curve-panel),scale_var(--time-quick)_var(--curve-panel)]'
const noteButtonClass =
  'min-h-[2rem] rounded-[8px] font-[620] [transition:background_var(--time-quick)] hover:bg-sheet/16 focus-visible:outline-marker max-medium:min-h-[2.5rem]'

function Note({ message }: { message: Message }) {
  const { text, isFault, action, leaving } = message
  const { formatMessage } = useIntl()
  const [hovered, setHovered] = useState(false)
  const [focused, setFocused] = useState(false)
  const held = hovered || focused
  // The time stands still while the pointer or the focus is on the message.
  useEffect(() => {
    if (held || leaving || isFault) return
    const timer = setTimeout(() => hide(m => m === message), action ? 10_000 : 6_000)
    return () => clearTimeout(timer)
  }, [held, leaving, isFault, action, message])
  const close = (e: MouseEvent) => {
    if (e.currentTarget.contains(document.activeElement)) leave()
    hide(m => m === message)
  }
  return (
    <div
      className={`${noteClass} ${isFault ? 'mt-2 max-w-[min(var(--reading-width),calc(100vw-2*var(--space-6)))] py-2 max-medium:max-w-none' : ''} ${isFault || action ? 'pe-2' : 'pe-4'} ${leaving ? leaveClass : stayClass}`}
      data-note={isFault ? 'fault' : 'message'}
      inert={leaving}
      tabIndex={-1}
      onPointerEnter={() => setHovered(true)}
      onPointerLeave={() => setHovered(false)}
      onFocus={() => setFocused(true)}
      onBlur={() => setFocused(false)}
    >
      {isFault && <Icon name="warning" />}
      <span className="min-w-0 wrap-anywhere max-medium:me-auto">{text}</span>
      {action && (
        <button
          className={`${noteButtonClass} px-[0.75rem]`}
          onClick={e => {
            close(e)
            action.run()
          }}
        >
          {action.name}
        </button>
      )}
      {isFault && (
        <IconButton
          className={`${noteButtonClass} inline-grid size-control-list place-items-center p-0 active:scale-97`}
          icon="x"
          name={formatMessage({ id: 'action.close' })}
          onClick={close}
        />
      )}
    </div>
  )
}
