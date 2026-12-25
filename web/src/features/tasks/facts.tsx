import { FormattedMessage, useIntl } from 'react-intl'
import type { StatusItem, TaskItem } from '../../api/gen/types'
import { Day } from '../../ui/Moment'
import { Face, SwatchLabel } from '../../ui/small'
import { daysBetween, today } from './dates'
import type { Words } from './useWords'

export const isFinished = (category?: StatusItem['category']) => category === 'done' || category === 'cancelled'

/** The day by which a task is due. If it has passed, that is said in words, and not only in red. */
export function Due({ day, isDone }: { day: string | null; isDone?: boolean }) {
  if (!day) return null
  const days = daysBetween(day, today())
  if (isDone || days <= 0) return <Day day={day} />
  return (
    <span className="font-[560] text-danger">
      <FormattedMessage id="due.late" values={{ day: <Day day={day} />, days }} />
    </span>
  )
}

const mostLabels = 3

/** `isLine`: in a row of a table, where nothing may stand below. */
export function Labels({ ids, words, isLine }: { ids: string[]; words: Words; isLine?: boolean }) {
  const known = ids.flatMap(id => words.labels.get(id) ?? []).toSorted((a, b) => a.name.localeCompare(b.name))
  if (!known.length) return null
  const more = known.slice(mostLabels)
  return (
    <span className={`flex min-w-0 gap-x-3 gap-y-0 ${isLine ? 'overflow-hidden' : 'flex-wrap'}`}>
      {known.slice(0, mostLabels).map(l => (
        <SwatchLabel key={l.id} name={l.name} colour={l.color} />
      ))}
      {more.length > 0 && (
        <span className="text-small text-muted" title={more.map(l => l.name).join(', ')}>
          <FormattedMessage id="labels.more" values={{ count: more.length }} />
        </span>
      )}
    </span>
  )
}

/** Whoever does it. Somebody who has left, or whom the reader may not see, has a sign too. */
export function Assignee({ task, words }: { task: TaskItem; words: Words }) {
  const { formatMessage } = useIntl()
  if (!task.assignee_id) return null
  const person = words.people.get(task.assignee_id)
  const name = person?.name ?? '?'
  return <Face name={name} label={formatMessage({ id: person?.active ? 'task.assigned' : 'task.assigned.gone' }, { name })} />
}
