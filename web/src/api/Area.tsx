import { useQueryErrorResetBoundary } from '@tanstack/react-query'
import { useLocation } from '@tanstack/react-router'
import { Component, Suspense, type ReactNode } from 'react'
import { Failed } from '../ui/Failed'
import { Loading } from '../ui/Loading'
import { MissingPart } from '../ui/Missing'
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
  const address = useLocation({ select: l => l.href })
  return (
    <Boundary failed={failed} address={address} onRetry={reset}>
      <Suspense fallback={loading}>{children}</Suspense>
    </Boundary>
  )
}

type BoundaryProps = { failed: ReactNode; address: string; onRetry: () => void; children: ReactNode }
type State = { has: boolean; fault?: unknown; address: string }

class Boundary extends Component<BoundaryProps, State> {
  override state: State = { has: false, address: this.props.address }

  static getDerivedStateFromError = (fault: unknown) => ({ has: true, fault })

  /** The fault of one page says nothing about the next, although the same part of the program shows both. */
  static getDerivedStateFromProps({ address, onRetry }: BoundaryProps, state: State) {
    if (address === state.address) return null
    onRetry()
    return { has: false, address }
  }

  override render() {
    const { has, fault } = this.state
    if (!has) return this.props.children
    if (fault instanceof RequestFault && fault.code === 'not_found') return <MissingPart />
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
