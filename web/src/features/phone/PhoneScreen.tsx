import { useNavigate } from '@tanstack/react-router'
import { useState } from 'react'
import { Sign } from '../navigation/Navigation'

const task = '/w/depot?task=OPS-12'

/** A message on the locked screen of a phone. Beside a mouse the phone has a frame; on a phone it is the whole page. */
export function PhoneScreen() {
  const [away, setAway] = useState(false)
  const navigate = useNavigate()
  const framed = matchMedia('(min-width: 768px)').matches
  const now = new Date()
  const openTask = () => (framed ? setAway(true) : void navigate({ href: task }))
  return (
    <main className="stage" id="main">
      <div className="phone">
        {framed && <iframe src={task} title="The app on the phone" inert={!away} />}
        <div className={`lock ${away ? 'away' : ''}`} inert={away}>
          <h1 className="hidden-text">Locked phone with a message</h1>
          <p className="time">{now.toLocaleTimeString('en-GB', { hour: '2-digit', minute: '2-digit' })}</p>
          <p>{now.toLocaleDateString('en-GB', { weekday: 'long', day: 'numeric', month: 'long' })}</p>
          <button className="push" onClick={openTask}>
            <Sign />
            <strong>Tom mentioned you in Replace the water filter</strong>
            <span className="muted">now</span>
            <span className="words">Can you check what we have in the store?</span>
          </button>
        </div>
      </div>
    </main>
  )
}
