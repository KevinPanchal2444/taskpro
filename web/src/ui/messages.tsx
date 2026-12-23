import { useEffect, useState } from 'react'
import { createStore } from './store'

type Message = { id: number; text: string; action?: { name: string; run: () => void }; leaving?: boolean }
const messages = createStore<Message[]>([])
const spoken = createStore('')
let last = 0

/** One short message at a time, at the bottom. A new one replaces the old one. */
export function say(text: string, action?: Message['action']) {
  hide()
  messages.set(all => [...all, { id: ++last, text, action }])
}

/** Only for screen readers. */
export const announce = (text: string) => spoken.set(() => text)

function hide() {
  messages.set(all => all.map(m => ({ ...m, leaving: true })))
  setTimeout(() => messages.set(all => all.filter(m => !m.leaving)), 200)
}

export function Messages() {
  return (
    <>
      <div className="notes" role="status">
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

function Note({ message: { text, action, leaving } }: { message: Message }) {
  const [held, setHeld] = useState(false)
  // The time stands still while the pointer or the focus is on the message.
  useEffect(() => {
    if (held || leaving) return
    const timer = setTimeout(hide, action ? 10_000 : 6_000)
    return () => clearTimeout(timer)
  }, [held, leaving, action])
  return (
    <div
      className={`note ${leaving ? 'leave' : ''}`}
      inert={leaving}
      onPointerEnter={() => setHeld(true)}
      onPointerLeave={() => setHeld(false)}
      onFocus={() => setHeld(true)}
      onBlur={() => setHeld(false)}
    >
      <span>{text}</span>
      {action && (
        <button
          onClick={() => {
            action.run()
            hide()
          }}
        >
          {action.name}
        </button>
      )}
    </div>
  )
}
