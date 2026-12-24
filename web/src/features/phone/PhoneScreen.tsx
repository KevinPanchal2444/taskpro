import { useNavigate } from '@tanstack/react-router'
import { useState } from 'react'
import { stageClass } from '../../ui/Missing'
import { Sign } from '../navigation'

const task = '/w/depot?task=OPS-12'

/** A message on the locked screen of a phone. Beside a mouse the phone has a frame; on a phone it is the whole page. */
export function PhoneScreen() {
  const [away, setAway] = useState(false)
  const navigate = useNavigate()
  const framed = matchMedia('(min-width: 768px)').matches
  const now = new Date()
  const openTask = () => (framed ? setAway(true) : void navigate({ href: task }))
  return (
    <main className={`${stageClass} relative flex-1 ring ring-line outline-0 max-medium:pb-0 max-medium:ring-0 medium:@container/page`} id="main">
      <div className="relative h-[min(50rem,calc(100dvh-4rem))] w-[24.375rem] overflow-hidden rounded-[2.375rem] bg-sheet shadow-[0_0_0_7px_var(--ink),var(--shadow-held)] max-medium:h-dvh max-medium:w-full max-medium:rounded-none max-medium:shadow-none">
        {framed && <iframe className="block size-full border-0" src={task} title="The app on the phone" inert={!away} />}
        <div
          className={`absolute inset-0 flex flex-col bg-lock px-[0.875rem] pt-[3.5rem] text-center text-on-lock transition-[translate] duration-panel ease-panel ${away ? 'translate-y-[-100%]' : ''}`}
          inert={away}
        >
          <h1 className="sr-only">Locked phone with a message</h1>
          <p className="text-[4.5rem] leading-[1] font-[600] tracking-[-0.02em] tabular-nums">
            {now.toLocaleTimeString('en-GB', { hour: '2-digit', minute: '2-digit' })}
          </p>
          <p>{now.toLocaleDateString('en-GB', { weekday: 'long', day: 'numeric', month: 'long' })}</p>
          <button
            className="mt-[5rem] grid grid-cols-[2.25rem_minmax(0,1fr)_auto] gap-x-3 gap-y-0 rounded-[18px] bg-float p-3 text-start text-[0.9375rem] leading-[1.3125rem] text-ink *:first:row-span-2 *:first:size-[2.25rem]"
            onClick={openTask}
          >
            <Sign />
            <strong>Tom mentioned you in Replace the water filter</strong>
            <span className="text-muted">now</span>
            <span>Can you check what we have in the store?</span>
          </button>
        </div>
      </div>
    </main>
  )
}
