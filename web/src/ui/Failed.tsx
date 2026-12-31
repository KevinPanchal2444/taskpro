import type { ReactNode } from 'react'
import { FormattedMessage } from 'react-intl'
import { Button } from './Button'
import { emptyClass } from './Empty'

type Props = {
  what: ReactNode
  children: ReactNode
  id?: string
  /** Nothing else is on the page, so this is its heading. */
  isPage?: boolean
  onRetry: () => void
}

/** Instead of something that could not be loaded: what it was, why, and a way to try again. */
export function Failed({ what, children, id, isPage, onRetry }: Props) {
  return (
    <div className={emptyClass} role="alert">
      <div>
        {isPage ? (
          <h1>{what}</h1>
        ) : (
          <p>
            <strong>{what}</strong>
          </p>
        )}
        <p>{children}</p>
      </div>
      <Button
        onClick={e => {
          // This button goes away, and may come back as another one.
          e.currentTarget.closest<HTMLElement>('[role="dialog"], main')?.focus({ preventScroll: true })
          onRetry()
        }}
      >
        <FormattedMessage id="action.try_again" />
      </Button>
      {id && (
        <p className="text-small wrap-anywhere text-muted">
          <FormattedMessage id="fault.id" values={{ id }} />
        </p>
      )}
    </div>
  )
}
