import type { ReactNode } from 'react'

/** At the top of the page, for what lasts. The empty area stays, because a screen reader reads out only what changes in an area that it knows. */
export const Bar = ({ children }: { children?: ReactNode }) => (
  <div className="top-bar" role="status" aria-live="polite">
    {children && <p>{children}</p>}
  </div>
)
