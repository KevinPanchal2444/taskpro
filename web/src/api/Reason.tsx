import { FormattedMessage } from 'react-intl'
import { RequestFault } from './request'

const known = ['busy', 'forbidden', 'no_answer', 'not_found', 'not_signed_in', 'too_many_requests'] as const

/** Says in words why something failed. `changing` when it was a change, because that may have been made without an answer. */
export function Reason({ fault, changing }: { fault: unknown; changing?: boolean }) {
  if (!(fault instanceof RequestFault)) return <FormattedMessage id="fault.own" />
  // Every answer of the server has a number. Without one, something else has answered in its place.
  const code = known.find(k => k === fault.code) ?? (fault.requestId ? 'internal' : 'no_answer')
  const id = changing && code === 'no_answer' ? 'fault.unsure' : (`fault.${code}` as const)
  return <FormattedMessage id={id} values={{ id: fault.requestId, seconds: fault.retryAfter }} />
}
