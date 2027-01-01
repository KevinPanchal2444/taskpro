import type { ReactNode } from 'react'
import { Icon } from '../../ui/Icon'
import { rowWidthClass } from '../../ui/small'

/** A row that opens and shows more below it. */
export const Unfold = ({ name, note, id, children }: { name: ReactNode; note?: ReactNode; id?: string; children: ReactNode }) => (
  <li className={rowWidthClass}>
    <details className="group/more">
      <summary
        className="flex min-h-[3rem] cursor-pointer list-none items-center gap-3 rounded-control px-2 [transition:background_var(--time-quick)] hover:bg-hover max-medium:rounded-none max-medium:px-4 max-medium:py-1 [&::-webkit-details-marker]:hidden"
        data-row-of={id}
      >
        <Icon name="caret-down" className="shrink-0 -rotate-90 text-[0.875rem] text-muted transition-transform duration-quick group-open/more:rotate-0" />
        <span className="flex min-w-0 flex-1 flex-wrap items-center gap-x-4">
          <span className="min-w-0 font-[500] wrap-anywhere">{name}</span>
          {note && <span className="text-muted">{note}</span>}
        </span>
      </summary>
      <div className="ps-[2.375rem] pe-2 pb-3 max-medium:pe-4">{children}</div>
    </details>
  </li>
)
