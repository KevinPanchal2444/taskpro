import { useEffect, useState } from 'react'
import { addDays, today } from './dates'

/** The day it is here. Whoever leaves the page open over midnight, or opens the lid in the morning, sees the new one. */
export function useToday() {
  const [day, setDay] = useState(today)
  useEffect(() => {
    let timer: ReturnType<typeof setTimeout>
    const look = () => {
      clearTimeout(timer)
      setDay(today())
      const midnight = new Date(`${addDays(today(), 1)}T00:00`).getTime()
      timer = setTimeout(look, midnight - Date.now() + 50)
    }
    look()
    document.addEventListener('visibilitychange', look)
    return () => {
      clearTimeout(timer)
      document.removeEventListener('visibilitychange', look)
    }
  }, [])
  return day
}
