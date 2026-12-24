import type { ReactNode } from 'react'
import { FormattedMessage } from 'react-intl'
import { Icon } from './Icon'
import { swatch, type Swatch } from './StatusBox'

/** Two letters for a person. With `label` screen readers hear it; without, the name must stand beside it. */
export function Face({ name, label }: { name: string; label?: string }) {
  const letters = name
    .split(' ')
    .map(word => [...word][0])
    .filter(Boolean)
    .slice(0, 2)
    .join('')
    .toUpperCase()
  return (
    <span
      className="inline-grid size-[1.5rem] shrink-0 place-items-center rounded-full bg-selected text-[0.6875rem] leading-[1] font-[620] tracking-[0] text-ink"
      title={label}
    >
      {/* A picture and no text, because the name of a button around it does not contain them. */}
      <span aria-hidden="true" data-letters={letters} className="before:content-[attr(data-letters)]" />
      {label && <span className="sr-only">{label}</span>}
    </span>
  )
}

export function SwatchLabel({ name, colour }: { name: string; colour: Swatch }) {
  return (
    <span
      className="inline-flex items-center gap-[0.375rem] text-small text-muted before:size-[0.5rem] before:rounded-[2.5px] before:bg-(--c) before:content-['']"
      style={swatch(colour)}
    >
      {name}
    </span>
  )
}

export function PriorityMark({ priority }: { priority: 'high' | 'urgent' | null }) {
  if (!priority) return null
  return (
    <span className="inline-flex items-center gap-1 whitespace-nowrap">
      <Icon name={priority === 'high' ? 'arrow-up' : 'caret-double-up'} className="text-[0.9375rem]" />
      <span className="in-data-row:@max-page-medium/page:hidden">
        <FormattedMessage id={`priority.${priority}`} />
      </span>
    </span>
  )
}

/** The margin and what belongs to it. Every page except the board is built from parts. What is no list, such as fields, takes a `div`. */
export function MarginPart({ margin, as: Content = 'ul', children }: { margin: ReactNode; as?: 'ul' | 'div'; children: ReactNode }) {
  return (
    <section
      className="group/part grid grid-cols-[var(--margin-column)_minmax(0,1fr)] gap-x-4 px-4 pt-2 pb-4 max-medium:grid-cols-[minmax(0,1fr)] max-medium:px-0 max-medium:pt-0 max-medium:pb-3 medium:@max-page-medium/page:grid-cols-[5.75rem_minmax(0,1fr)] medium:@max-page-medium/page:px-3"
      data-part
    >
      <header className="sticky top-0 self-start pt-[0.625rem] text-end font-[600] medium:group-has-data-person-row/part:pt-[0.875rem] medium:has-data-day:pt-[0.125rem] max-medium:z-2 max-medium:bg-sheet max-medium:px-4 max-medium:py-[0.375rem] max-medium:text-start">
        {margin}
      </header>
      <Content>{children}</Content>
    </section>
  )
}

/** Around the fields of a page, so that they line up with what stands beside the margin and stay narrow enough to read. */
export const formClass = 'max-w-[27rem] ps-2 pb-4 max-medium:px-4'
