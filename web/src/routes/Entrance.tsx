import { useQuery } from '@tanstack/react-query'
import type { ReactNode } from 'react'
import { queries } from '../api/queries'
import { Sign } from '../features/navigation'
import { usePageTitle } from '../ui/usePageTitle'

/** The one column of the pages before the frame: signing in, invitation, set-up. Above it stands what this server is called. */
export function Entrance({ title, children }: { title: string; children: ReactNode }) {
  usePageTitle(title)
  const { data: about } = useQuery(queries.about)
  return (
    <div className="mx-auto w-full max-w-[24.5rem] px-4 pt-[min(16dvh,9rem)] pb-12">
      <p className="mb-6 flex min-h-[1.75rem] items-center gap-3 font-[620]">
        <Sign />
        {about?.name}
      </p>
      <h1>{title}</h1>
      {children}
    </div>
  )
}

/** What came of a form. Always there, because a screen reader reads out only what changes in an area that it knows. */
export const Result = ({ children }: { children: ReactNode }) => <div role="status">{children}</div>

export const entranceTextClass = 'mt-3'
