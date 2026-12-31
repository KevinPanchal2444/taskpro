import { useState, type ReactNode } from 'react'
import { Icon } from './Icon'
import { swatch, type Swatch } from './StatusBox'

/** The picture of a person, or two letters. With `label` screen readers hear it; without, the name must stand beside it. */
export function Face({ name, label, picture, isLarge }: { name: string; label?: string; picture?: string; isLarge?: boolean }) {
  const [missing, setMissing] = useState<string>()
  const letters = name
    .split(' ')
    .map(word => [...word][0])
    .filter(Boolean)
    .slice(0, 2)
    .join('')
    .toUpperCase()
  return (
    <span
      className={`inline-grid shrink-0 place-items-center overflow-hidden rounded-full bg-selected leading-[1] font-[620] tracking-[0] text-ink ${isLarge ? 'size-[4rem] text-heading' : 'size-[1.5rem] text-[0.6875rem]'}`}
      title={label}
    >
      {/* A picture and no text, because the name of a button around it does not contain them. */}
      {picture && picture !== missing ? (
        <img src={picture} alt="" className="size-full object-cover" draggable={false} decoding="async" onError={() => setMissing(picture)} />
      ) : (
        <span aria-hidden="true" data-letters={letters} className="before:content-[attr(data-letters)]" />
      )}
      {label && <span className="sr-only">{label}</span>}
    </span>
  )
}

/** A name with its colour. A type of tasks has a symbol in that colour instead of the small square. */
export function SwatchLabel({ name, colour, icon }: { name: string; colour: Swatch; icon?: string }) {
  return (
    <span
      className={`inline-flex max-w-full min-w-0 items-center gap-[0.375rem] text-small text-muted ${icon ? '' : "before:size-[0.5rem] before:shrink-0 before:rounded-[2.5px] before:bg-(--c) before:content-['']"}`}
      style={swatch(colour)}
    >
      {icon && <Icon name={icon} className="shrink-0 text-[1rem] text-(--c)" />}
      <span className="truncate" title={name}>
        {name}
      </span>
    </span>
  )
}

/** The margin, which is the title for screen readers, and what belongs to it. Every page except the board is built from parts. What is no list, such as fields, takes a `div`. */
export function MarginPart({ margin, as: Content = 'ul', children }: { margin: ReactNode; as?: 'ul' | 'div'; children: ReactNode }) {
  return (
    <section
      className="group/part grid grid-cols-[var(--margin-column)_minmax(0,1fr)] gap-x-4 px-4 pt-2 pb-4 max-medium:grid-cols-[minmax(0,1fr)] max-medium:px-0 max-medium:pt-0 max-medium:pb-3 medium:@max-page-medium/page:grid-cols-[5.75rem_minmax(0,1fr)] medium:@max-page-medium/page:px-3"
      data-part
    >
      <header className="sticky top-0 self-start pt-[0.625rem] text-end font-[600] medium:group-has-data-person-row/part:pt-[0.875rem] medium:has-data-day:pt-[0.125rem] max-medium:z-2 max-medium:bg-sheet max-medium:px-4 max-medium:py-[0.375rem] max-medium:text-start">
        {margin && <h2 className="text-interface font-[600] tracking-[inherit]">{margin}</h2>}
      </header>
      <Content>{children}</Content>
    </section>
  )
}

/** For rows with a button at their end, so that it stands near the name. */
export const rowWidthClass = 'medium:max-w-[48rem]'

/** Around the fields of a page, so that they line up with what stands beside the margin and stay narrow enough to read. */
export const formClass = 'max-w-[27rem] ps-2 pb-4 max-medium:px-4'
