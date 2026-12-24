import type { ReactNode } from 'react'

/** At the top of the page, for what lasts. The empty area stays, because a screen reader reads out only what changes in an area that it knows. */
export const Bar = ({ children }: { children?: ReactNode }) => (
  <div role="status" aria-live="polite">
    {children && <p className="bg-danger px-4 py-2 text-center font-[500] text-on-danger">{children}</p>}
  </div>
)
