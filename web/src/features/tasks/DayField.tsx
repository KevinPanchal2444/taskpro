import { useState } from 'react'
import { TextField } from '../../ui/fields'
import { lastDay } from './span'

/** Keeps what is typed: until the year is whole it is one like 0002, with which the field would be emptied. */
export function DayField({ label, day = '', onDay }: { label: string; day?: string; onDay: (day?: string) => void }) {
  const [typed, setTyped] = useState(day)
  const type = (value: string) => {
    setTyped(value)
    if (!value || value >= '1000') onDay(value || undefined)
  }
  return <TextField type="date" max={lastDay} label={label} value={typed} onChange={e => type(e.target.value)} />
}
