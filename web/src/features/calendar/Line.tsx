import { memo } from 'react'
import { useIntl } from 'react-intl'
import type { StatusItem, TaskItem } from '../../api/gen/types'
import { StatusBox } from '../../ui/StatusBox'
import { heldClass } from '../board'
import { isFinished } from '../tasks'

const lineClass =
  'flex min-h-[1.625rem] items-center gap-[0.375rem] rounded-[6px] px-[0.375rem] select-none [transition:background_var(--time-quick)] [-webkit-touch-callout:none] *:[svg]:size-[0.875rem] *:[svg]:shrink-0 max-medium:min-h-[2.75rem] max-medium:rounded-control max-medium:bg-raised max-medium:px-3 max-medium:shadow-card max-medium:*:[svg]:size-[1.125rem] data-held:bg-raised'

type Props = { task: TaskItem; status: StatusItem; isOpen: boolean; isHeld: boolean; /** The tab key comes here. */ isStop: boolean; mayMove: boolean }

/** A task in the calendar: the box and the title. */
export const Line = memo(function Line({ task: { id, key, title }, status, isOpen, isHeld, isStop, mayMove }: Props) {
  const { formatMessage } = useIntl()
  return (
    <li
      className={`${lineClass} ${heldClass} ${mayMove ? 'cursor-grab' : 'cursor-pointer'} ${isOpen ? 'bg-selected inset-ring inset-ring-action' : 'hover:bg-hover'}`}
      data-slot={isHeld ? '' : undefined}
      // eslint-disable-next-line jsx-a11y/no-noninteractive-tabindex -- the arrow keys go from task to task, as on the board
      tabIndex={isStop ? 0 : -1}
      data-card={id}
      data-open={key}
      data-glide={id}
      aria-label={formatMessage({ id: 'task.card' }, { key, title, status: status.name })}
      title={title}
    >
      <StatusBox category={status.category} colour={status.color} />
      <button type="button" tabIndex={-1} className={`min-w-0 flex-1 cursor-[inherit] truncate text-start text-small font-[500] max-medium:text-[1rem] ${isFinished(status.category) ? 'text-muted line-through' : ''}`}>
        {title}
      </button>
    </li>
  )
})
