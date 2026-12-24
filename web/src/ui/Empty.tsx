import type { ReactNode } from 'react'

/** Where the first entry will be: one sentence that says what belongs here, and the button that starts it. */
export const Empty = ({ text, children }: { text: ReactNode; children?: ReactNode }) => (
  <div className="empty">
    <p>{text}</p>
    {children}
  </div>
)
