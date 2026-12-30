import { FormattedMessage } from 'react-intl'
import { RequestFault } from './request'

const known = [
  'already_exists',
  'busy',
  'confirmation_required',
  'conflict',
  'files_gone',
  'filter_invalid',
  'forbidden',
  'idempotency_mismatch',
  'internal',
  'last_owner',
  'no_answer',
  'not_found',
  'not_loaded',
  'not_readable',
  'not_signed_in',
  'storage_full',
  'too_large',
  'too_many_requests',
  'unsure',
  'validation_failed',
] as const

/** Says in words why something failed. `changing` when it was a change, because that may have been made without an answer. */
export function Reason({ fault, changing }: { fault: unknown; changing?: boolean }) {
  if (!(fault instanceof RequestFault)) return <FormattedMessage id="fault.own" />
  // Its sentence says more than "some fields", where no form shows it at the field.
  if (fault.code === 'validation_failed' && fault.fields.length) return fault.fields.map(f => f.message).join(' ')
  const code = known.find(k => k === fault.code) ?? 'refused'
  const id = changing && code === 'no_answer' ? 'fault.unsure' : (`fault.${code}` as const)
  const seconds = fault.retryAfter
  return <FormattedMessage id={id} values={{ id: fault.requestId || 'none', seconds, minutes: seconds > 60 ? Math.ceil(seconds / 60) : 0 }} />
}
