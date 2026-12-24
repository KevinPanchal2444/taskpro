import { useQueryErrorResetBoundary } from '@tanstack/react-query'
import { Component, Suspense, type ReactNode } from 'react'
import { Failed } from '../ui/Failed'
import { Loading } from '../ui/Loading'
import { Missing } from '../ui/Missing'
import { Reason } from './Reason'
import { RequestFault } from './request'

type Props = {
  /** What to say if it fails, for example "The people could not be loaded". */
  failed: ReactNode
  /** The shapes of what will stand here. */
  loading?: ReactNode
  children: ReactNode
}

/** A part of a page that loads and fails by itself, so that the rest stays usable. What is inside loads with `useSuspenseQuery`. */
export function Area({ failed, loading = <Loading />, children }: Props) {
  const { reset } = useQueryErrorResetBoundary()
  return (
    <Boundary failed={failed} onRetry={reset}>
      <Suspense fallback={loading}>{children}</Suspense>
    </Boundary>
  )
}

class Boundary extends Component<{ failed: ReactNode; onRetry: () => void; children: ReactNode }> {
  override state: { has: boolean; fault?: unknown } = { has: false }

  static getDerivedStateFromError = (fault: unknown) => ({ has: true, fault })

  override render() {
    const { has, fault } = this.state
    if (!has) return this.props.children
    if (fault instanceof RequestFault && fault.code === 'not_found') return <Missing />
    const retry = () => {
      this.props.onRetry()
      this.setState({ has: false })
    }
    return (
      <Failed what={this.props.failed} id={fault instanceof RequestFault ? fault.requestId : ''} onRetry={retry}>
        <Reason fault={fault} />
      </Failed>
    )
  }
}
