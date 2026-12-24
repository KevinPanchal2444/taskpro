import type { ReactNode } from 'react'
import { FormattedMessage } from 'react-intl'
import { Button } from './Button'

/** Instead of something that could not be loaded: what it was, why, and a way to try again. */
export function Failed({ what, children, id, onRetry }: { what: ReactNode; children: ReactNode; id?: string; onRetry: () => void }) {
  return (
    <div className="empty" role="alert">
      <div>
        <p>
          <strong>{what}</strong>
        </p>
        <p>{children}</p>
      </div>
      <Button onClick={onRetry}>
        <FormattedMessage id="action.try_again" />
      </Button>
      {id && (
        <p className="help">
          <FormattedMessage id="fault.id" values={{ id }} />
        </p>
      )}
    </div>
  )
}
