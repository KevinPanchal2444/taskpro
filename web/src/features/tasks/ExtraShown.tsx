import { FormattedMessage, useIntl } from 'react-intl'
import type { TaskItem, UsedField } from '../../api/gen/types'
import { Icon } from '../../ui/Icon'
import { Day } from '../../ui/Moment'
import { Face, SwatchLabel } from '../../ui/small'
import { extraName, extraValue } from './extra'
import type { Words } from './useWords'

/** The value of an extra field as a task and a list show it, or nothing if it is empty. */
export function ExtraShown({ field, task, words, isLine }: { field: UsedField; task: TaskItem; words: Words; /** In a row of a table, where nothing may stand below. */ isLine?: boolean }) {
  const { formatNumber } = useIntl()
  const value = extraValue(task, extraName(field.id))
  if (value === null) return null
  const option = (id: string) => {
    const known = field.options.find(o => o.id === id)
    return known && <SwatchLabel key={id} name={known.name} colour={known.color} />
  }
  switch (field.kind) {
    case 'number':
      return <span className="truncate tabular-nums">{formatNumber(value as number, { maximumFractionDigits: 15 })}</span>
    case 'date':
      return <Day day={value as string} />
    case 'select':
      return option(value as string)
    case 'multi_select':
      return <span className={`flex min-w-0 gap-x-3 ${isLine ? 'overflow-hidden' : 'flex-wrap'}`}>{(value as string[]).map(option)}</span>
    case 'checkbox':
      return (
        <>
          <Icon name="check" className="text-[1rem]" />
          <FormattedMessage id="task.extra.yes" />
        </>
      )
    case 'person': {
      const person = words.people.get(value as string)
      const name = person?.name ?? '?'
      return (
        <>
          <Face name={name} picture={person?.picture} />
          <span className="truncate">{name}</span>
        </>
      )
    }
  }
  return (
    <span className="truncate" title={value as string}>
      {value as string}
    </span>
  )
}
