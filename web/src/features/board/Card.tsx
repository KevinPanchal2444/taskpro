import { memo } from 'react'
import { useIntl } from 'react-intl'
import type { StatusItem, TaskItem } from '../../api/gen/types'
import { plainClass } from '../../ui/Button'
import { Icon } from '../../ui/Icon'
import { PriorityMark } from '../../ui/Priority'
import { SwatchLabel } from '../../ui/small'
import { Assignee, Due, isFinished, Labels, type Words } from '../tasks'

// In the hand it is a copy that follows the pointer. The place where it will land carries the highlighter.
// Cards out of sight cost nothing, also while the page changes its width beside an opening task.
const cardClass =
  'group/card relative grid grid-cols-[minmax(0,1fr)] gap-2 rounded-card bg-raised p-3 [contain-intrinsic-size:auto_6rem] [content-visibility:auto] select-none [transition:box-shadow_var(--time-quick),background_var(--time-quick)] [-webkit-touch-callout:none] data-held:pointer-events-none data-held:fixed data-held:z-20 data-held:m-0 data-held:cursor-grabbing data-held:list-none data-held:shadow-held data-held:[content-visibility:visible] data-held:[will-change:transform] data-landing:bg-marker/34 data-landing:shadow-none data-landing:inset-ring-2 data-landing:inset-ring-marker data-landing:*:invisible data-slot:bg-marker/34 data-slot:shadow-none data-slot:inset-ring-2 data-slot:inset-ring-marker data-slot:*:invisible'
const moveClass = `${plainClass} absolute top-1 end-1 bg-raised medium:not-group-hover/card:not-group-focus-within/card:not-focus-visible:opacity-0 max-medium:size-[2.75rem]`

type Props = {
  task: TaskItem
  status: StatusItem
  words: Words
  /** The task stands beside the board. */
  isOpen: boolean
  isHeld: boolean
  /** The tab key comes here. From here the arrow keys go on. */
  isStop: boolean
  mayMove: boolean
}

// Remembered, because a column may hold hundreds and most of them stay as they are.
export const Card = memo(function Card({ task, status, words, isOpen, isHeld, isStop, mayMove }: Props) {
  const { formatMessage } = useIntl()
  const { id, key, title, counts, type_id, due_date, priority, label_ids } = task
  const type = words.types.get(type_id)
  const numbers = [
    { icon: 'chat-circle', count: counts.comments, text: counts.comments, name: 'task.comments' as const },
    { icon: 'list-checks', count: counts.subtasks, text: `${counts.subtasks_done}/${counts.subtasks}`, name: 'task.subtasks' as const },
  ]
  return (
    <li
      className={`${cardClass} ${mayMove ? 'cursor-grab' : 'cursor-pointer'} ${isOpen ? 'ring-2 ring-action' : 'shadow-card hover:shadow-lift'}`}
      data-slot={isHeld ? '' : undefined}
      // eslint-disable-next-line jsx-a11y/no-noninteractive-tabindex -- the arrow keys go from card to card, see keys.ts
      tabIndex={isStop ? 0 : -1}
      data-card={id}
      data-open={key}
      data-glide={id}
      aria-label={formatMessage({ id: 'task.card' }, { key, title, status: status.name })}
    >
      <button type="button" className={`line-clamp-3 cursor-[inherit] font-[500] text-pretty wrap-anywhere max-medium:text-[1rem] max-medium:leading-[1.375rem] ${mayMove ? 'max-medium:pe-8' : ''}`} tabIndex={-1}>
        {title}
      </button>
      {mayMove && (
        <button type="button" className={moveClass} tabIndex={-1} data-move={id} aria-label={formatMessage({ id: 'task.move.open' }, { key })}>
          <Icon name="arrows-out-cardinal" />
        </button>
      )}
      <Labels ids={label_ids} words={words} />
      <div className="relative flex min-h-[1.5rem] flex-wrap items-center gap-x-3 gap-y-1 pe-[2rem] text-small text-muted">
        {type && !type.is_default && <SwatchLabel name={type.name} colour={type.color} />}
        <span className="tabular-nums font-stretch-92%">{key}</span>
        <Due day={due_date} isDone={isFinished(status.category)} />
        <PriorityMark priority={priority} />
        {numbers.map(
          ({ icon, count, text, name }) =>
            count > 0 && (
              <span key={icon} className="inline-flex items-center gap-1 whitespace-nowrap">
                <Icon name={icon} className="text-[0.9375rem]" />
                <span aria-hidden="true">{text}</span>
                <span className="sr-only">{formatMessage({ id: name }, { count, done: counts.subtasks_done })}</span>
              </span>
            ),
        )}
        <span className="absolute end-0 bottom-0">
          <Assignee task={task} words={words} />
        </span>
      </div>
    </li>
  )
})
