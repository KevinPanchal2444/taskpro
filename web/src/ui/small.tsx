import type { ReactNode } from 'react'
import { FormattedMessage } from 'react-intl'
import { Icon } from './Icon'
import { swatch, type Swatch } from './StatusBox'

/** Two letters for a person. With `label` screen readers hear it; without, the name must stand beside it. */
export function Face({ name, label }: { name: string; label?: string }) {
  const letters = name
    .split(' ')
    .map(word => word[0])
    .join('')
    .slice(0, 2)
    .toUpperCase()
  return (
    <span className="face" title={label}>
      <span aria-hidden="true">{letters}</span>
      {label && <span className="hidden-text">{label}</span>}
    </span>
  )
}

export function SwatchLabel({ name, colour }: { name: string; colour: Swatch }) {
  return (
    <span className="label" style={swatch(colour)}>
      {name}
    </span>
  )
}

export function PriorityMark({ priority }: { priority: 'high' | 'urgent' | null }) {
  if (!priority) return null
  return (
    <span className="with-icon">
      <Icon name={priority === 'high' ? 'arrow-up' : 'caret-double-up'} />
      <span className="word">
        <FormattedMessage id={`priority.${priority}`} />
      </span>
    </span>
  )
}

/** The margin and what belongs to it. Every page except the board is built from parts. What is no list, such as fields, takes a `div`. */
export function MarginPart({ margin, as: Content = 'ul', children }: { margin: ReactNode; as?: 'ul' | 'div'; children: ReactNode }) {
  return (
    <section className="part">
      <header>{margin}</header>
      <Content>{children}</Content>
    </section>
  )
}
