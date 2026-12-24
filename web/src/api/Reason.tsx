import { FormattedMessage } from 'react-intl'
import { RequestFault } from './request'

const known = [
  'already_exists',
  'busy',
  'confirmation_required',
  'conflict',
  'forbidden',
  'internal',
  'last_owner',
  'no_answer',
  'not_found',
  'not_signed_in',
  'too_large',
  'too_many_requests',
  'unsure',
  'validation_failed',
] as const

/** Says in words why something failed. `changing` when it was a change, because that may have been made without an answer. */
export function Reason({ fault, changing }: { fault: unknown; changing?: boolean }) {
  if (!(fault instanceof RequestFault)) return <FormattedMessage id="fault.own" />
  const code = known.find(k => k === fault.code) ?? 'refused'
  const id = changing && code === 'no_answer' ? 'fault.unsure' : (`fault.${code}` as const)
  return <FormattedMessage id={id} values={{ id: fault.requestId || 'none', seconds: fault.retryAfter }} />
}
