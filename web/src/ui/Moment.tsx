import { FormattedMessage, useIntl } from 'react-intl'

const dayNumber = (date: Date) => Date.UTC(date.getFullYear(), date.getMonth(), date.getDate()) / 86_400_000
const near = { [-1]: 'day.yesterday', 0: 'day.today', 1: 'day.tomorrow' } as const
const isNear = (days: number): days is -1 | 0 | 1 => days in near

/** A day such as 2026-12-28: "Today", "28 Dec", and with the year if it is another one. */
export function Day({ day }: { day: string }) {
  const { formatDate } = useIntl()
  const date = new Date(`${day}T12:00`) // Without the time it would be midnight in London, which is another day in New York.
  const now = new Date()
  const days = dayNumber(date) - dayNumber(now)
  const year = date.getFullYear() === now.getFullYear() ? undefined : 'numeric'
  return <time dateTime={day}>{isNear(days) ? <FormattedMessage id={near[days]} /> : formatDate(date, { day: 'numeric', month: 'short', year })}</time>
}

/** A moment such as 2027-03-01T09:30:00Z: "14:05 today", before that "Mon 21 Dec". The exact time is in the tooltip. */
export function Moment({ at }: { at: string }) {
  const { formatDate, formatTime } = useIntl()
  const date = new Date(at)
  const now = new Date()
  const time = formatTime(date)
  const year = date.getFullYear() === now.getFullYear() ? undefined : 'numeric'
  return (
    <time dateTime={at} title={formatDate(date, { dateStyle: 'full', timeStyle: 'long' })}>
      {dayNumber(date) === dayNumber(now) ? (
        <FormattedMessage id="moment.today" values={{ time }} />
      ) : (
        formatDate(date, { weekday: 'short', day: 'numeric', month: 'short', year })
      )}
    </time>
  )
}
