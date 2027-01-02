import { FormattedMessage } from 'react-intl'

const known = [
  'account_created',
  'account_deleted',
  'activated',
  'address_change_started',
  'address_change_stopped',
  'address_changed',
  'admin_ended',
  'code_failed',
  'confirm_failed',
  'deactivated',
  'made_admin',
  'owner_named',
  'password_changed',
  'password_link',
  'password_reset',
  'password_right',
  'password_stopped',
  'provider_added',
  'provider_changed',
  'provider_connected',
  'provider_disconnected',
  'provider_removed',
  'recovery_code_used',
  'recovery_codes_new',
  'second_step_off',
  'second_step_on',
  'second_step_reset',
  'secret_key_changed',
  'session_ended',
  'sessions_ended',
  'settings_changed',
  'setup_completed',
  'sign_in',
  'sign_in_failed',
  'sign_in_provider',
  'signed_out_by_admin',
  'token_created',
  'token_revoked',
] as const

/** What happened to an account, in words. */
export function EventKind({ kind }: { kind: string }) {
  const is = known.find(k => k === kind)
  return is ? <FormattedMessage id={`security.${is}`} /> : <FormattedMessage id="security.other" values={{ kind }} />
}
