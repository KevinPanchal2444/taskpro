// Days are written as 2026-12-28, without a time, so that no time zone can move them.

const noon = (day: string) => new Date(`${day}T12:00`)

export function toDay(date: Date) {
  const two = (n: number) => String(n).padStart(2, '0')
  return `${date.getFullYear()}-${two(date.getMonth() + 1)}-${two(date.getDate())}`
}

export const today = () => toDay(new Date())

export function addDays(day: string, count: number) {
  const date = noon(day)
  date.setDate(date.getDate() + count)
  return toDay(date)
}

export const daysBetween = (from: string, to: string) => Math.round((noon(to).getTime() - noon(from).getTime()) / 86_400_000)

/** "28 Dec", and with the year if it is another one. */
export function shortDay(day: string, now = today()) {
  const year = day.slice(0, 4) === now.slice(0, 4) ? undefined : 'numeric'
  return noon(day).toLocaleDateString('en-GB', { day: 'numeric', month: 'short', year })
}

export const weekday = (day: string) => noon(day).toLocaleDateString('en-GB', { weekday: 'long' })
export const dayOfMonth = (day: string) => noon(day).getDate()

/** "Today", "Tomorrow", "28 Dec" or "18 Dec, 5 days late". */
export function dueText(day: string, now = today()) {
  const left = daysBetween(now, day)
  if (left < 0) return `${shortDay(day, now)}, ${-left} ${left === -1 ? 'day' : 'days'} late`
  return left === 0 ? 'Today' : left === 1 ? 'Tomorrow' : shortDay(day, now)
}

export function nextMonday(day: string) {
  const weekdayNumber = noon(day).getDay()
  return addDays(day, (8 - weekdayNumber) % 7 || 7)
}
