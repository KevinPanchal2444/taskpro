import { FormattedMessage } from 'react-intl'
import { Icon } from './Icon'

/** From the least to the most, as the server counts them. */
export const priorities = ['none', 'low', 'medium', 'high', 'urgent'] as const
const priorityIcons = [undefined, 'arrow-down', undefined, 'arrow-up', 'caret-double-up']

/** Nothing for no priority, and for a medium one only the word. In a row on a narrow screen, but not on paper, the icon stands alone. */
export function PriorityMark({ priority }: { priority: number }) {
  if (!priority) return null
  const icon = priorityIcons[priority]
  return (
    <span className="inline-flex items-center gap-1 whitespace-nowrap">
      {icon && <Icon name={icon} className="text-[0.9375rem]" />}
      <span className={icon ? 'in-data-row:max-medium:not-print:sr-only' : undefined}>
        <FormattedMessage id={`priority.${priorities[priority]!}`} />
      </span>
    </span>
  )
}
