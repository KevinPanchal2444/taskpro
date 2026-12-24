import { useEffect, useState, type ReactNode } from 'react'
import { useIntl } from 'react-intl'
import { IconButton } from './Button'
import { Icon } from './Icon'
import { createStore } from './store'

type Message = { id: number; text: ReactNode; isFault?: boolean; action?: { name: ReactNode; run: () => void }; leaving?: boolean }
const messages = createStore<Message[]>([])
const spoken = createStore('')
let last = 0

function show(message: Omit<Message, 'id'>) {
  hide(m => !m.isFault === !message.isFault)
  messages.set(all => [...all, { id: ++last, ...message }])
}

/** One short message at a time, at the bottom. A new one replaces the old one. */
export const say = (text: ReactNode, action?: Message['action']) => show({ text, action })

/** Something failed. It stays until it is closed or something else fails; other messages stand beside it. */
export const complain = (text: ReactNode) => show({ text, isFault: true })

/** Only for screen readers. */
export const announce = (text: string) => spoken.set(() => text)

function hide(which: (message: Message) => boolean) {
  messages.set(all => all.map(m => (which(m) ? { ...m, leaving: true } : m)))
  setTimeout(() => messages.set(all => all.filter(m => !m.leaving)), 200)
}

export function Messages() {
  return (
    <>
      {/* `aria-live` although the role says it, because an open dialog hides everything from screen readers that does not have it. */}
      <div className="notes" role="status" aria-live="polite">
        {messages.use().map(m => (
          <Note key={m.id} message={m} />
        ))}
      </div>
      <div className="hidden-text" aria-live="polite">
        {spoken.use()}
      </div>
    </>
  )
}

function Note({ message }: { message: Message }) {
  const { text, isFault, action, leaving } = message
  const { formatMessage } = useIntl()
  const [held, setHeld] = useState(false)
  // The time stands still while the pointer or the focus is on the message.
  useEffect(() => {
    if (held || leaving || isFault) return
    const timer = setTimeout(() => hide(m => m === message), action ? 10_000 : 6_000)
    return () => clearTimeout(timer)
  }, [held, leaving, isFault, action, message])
  return (
    <div
      className={`note ${isFault ? 'fault' : ''} ${leaving ? 'leave' : ''}`}
      inert={leaving}
      onPointerEnter={() => setHeld(true)}
      onPointerLeave={() => setHeld(false)}
      onFocus={() => setHeld(true)}
      onBlur={() => setHeld(false)}
    >
      {isFault && <Icon name="warning" />}
      <span>{text}</span>
      {action && (
        <button
          onClick={() => {
            action.run()
            hide(m => m === message)
          }}
        >
          {action.name}
        </button>
      )}
      {isFault && <IconButton icon="x" name={formatMessage({ id: 'action.close' })} onClick={() => hide(m => m === message)} />}
    </div>
  )
}
