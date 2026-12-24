import { useQueryErrorResetBoundary } from '@tanstack/react-query'
import { useRouter, type ErrorComponentProps } from '@tanstack/react-router'
import { useIntl } from 'react-intl'
import { Reason } from '../api/Reason'
import { Failed } from '../ui/Failed'
import { usePageTitle } from '../ui/usePageTitle'

/** Instead of a page that failed as a whole. */
export function PageFault({ error, reset }: ErrorComponentProps) {
  const router = useRouter()
  const queries = useQueryErrorResetBoundary()
  const title = useIntl().formatMessage({ id: 'fault.page' })
  usePageTitle(title)
  const retry = () => {
    queries.reset()
    reset()
    void router.invalidate()
  }
  return (
    <Failed what={title} isPage onRetry={retry}>
      <Reason fault={error} />
    </Failed>
  )
}
