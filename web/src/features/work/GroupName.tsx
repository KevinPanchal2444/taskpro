import { FormattedMessage, useIntl } from 'react-intl'

/** In the margin: a word, or the day with its number. Today carries the highlighter. */
export function GroupName({ name, today }: { name: string; today: string }) {
  const { formatDate } = useIntl()
  if (name === 'overdue' || name === 'later' || name === 'none')
    return (
      <h2 className={`text-interface font-[600] ${name === 'overdue' ? 'text-danger' : ''}`}>
        <FormattedMessage id={`work.${name}`} />
      </h2>
    )
  const date = new Date(`${name}T12:00`)
  const isToday = name === today
  return (
    <h2
      className="ms-auto w-fit rounded-control px-2 py-1 leading-[1.2] tracking-[0] data-today:bg-marker data-today:text-on-marker max-medium:-ms-2 max-medium:flex max-medium:items-baseline max-medium:gap-2"
      data-day={name}
      data-today={isToday || undefined}
    >
      {isToday && (
        <span className="sr-only">
          <FormattedMessage id="day.today" />
        </span>
      )}{' '}
      <span className="block text-small font-[500]">{formatDate(date, { weekday: 'long' })}</span>{' '}
      <span className="block text-heading font-[620] tabular-nums">
        {formatDate(date, { day: 'numeric' })}
        <span className="sr-only"> {formatDate(date, { month: 'long' })}</span>
      </span>
    </h2>
  )
}
