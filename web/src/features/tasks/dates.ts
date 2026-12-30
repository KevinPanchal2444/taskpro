// Days are written as 2026-12-28, without a time, so that no time zone can move them.

const noon = (day: string) => new Date(`${day}T12:00`)

export function toDay(date: Date) {
  const two = (n: number) => String(n).padStart(2, '0')
  return `${date.getFullYear()}-${two(date.getMonth() + 1)}-${two(date.getDate())}`
}

/** Whether this is a day that exists. */
export const isDay = (day: unknown): day is string => typeof day === 'string' && /^\d{4}-\d\d-\d\d$/.test(day) && toDay(noon(day)) === day

export const today = () => toDay(new Date())

export function addDays(day: string, count: number) {
  const date = noon(day)
  date.setDate(date.getDate() + count)
  return toDay(date)
}

export const daysBetween = (from: string, to: string) => Math.round((noon(to).getTime() - noon(from).getTime()) / 86_400_000)

export function nextMonday(day: string) {
  const weekdayNumber = noon(day).getDay()
  return addDays(day, (8 - weekdayNumber) % 7 || 7)
}
