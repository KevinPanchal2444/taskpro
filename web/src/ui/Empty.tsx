import type { ReactNode } from 'react'

export const emptyClass = 'grid justify-items-start gap-3 px-1 py-3 *:[a,button]:mt-1 max-medium:px-4'

/** Where the first entry will be: one sentence that says what belongs here, and the button that starts it. */
export const Empty = ({ text, children }: { text: ReactNode; children?: ReactNode }) => (
  <div className={emptyClass}>
    <p>{text}</p>
    {children}
  </div>
)
