import '../../i18n/account'
import { useEffect, type ReactNode } from 'react'
import { FormattedMessage } from 'react-intl'
import { ask } from '../../api/ask'
import { Reason } from '../../api/Reason'
import { useChange } from '../../api/useChange'
import { buttonLooks } from '../../ui/Button'
import { Wrong } from '../../ui/fields'

type Provider = { id: string; name: string }
type Purpose = 'sign_in' | 'connect' | 'confirm'

/** The page /signed-in tells the others that it was opened. */
const channel = 'signed-in'
export const signedInPage = '/signed-in'
export function tellOthers() {
  const tabs = new BroadcastChannel(channel)
  tabs.postMessage('')
  tabs.close()
}

/** Leaves this page for the one of a provider, and comes back to `to`. */
export const useSignOn = (purpose: Purpose, to: string) =>
  useChange({
    mutationFn: async (provider: Provider) => {
      const { address } = await ask('POST /auth/oidc/{provider_id}/start', { path: { provider_id: provider.id }, body: { purpose, to } })
      location.assign(address)
    },
  })

/** In another tab, so that what was typed on this page stays. That tab says when it is done. */
function useSignOnBeside(purpose: Purpose, onDone?: () => void) {
  useEffect(() => {
    if (!onDone) return
    const tabs = new BroadcastChannel(channel)
    tabs.onmessage = () => onDone()
    return () => tabs.close()
  }, [onDone])
  return useChange({
    mutationFn: async (provider: Provider) => {
      const tab = window.open('about:blank') // at once: browsers let a page open a tab only right after a press
      try {
        const { address } = await ask('POST /auth/oidc/{provider_id}/start', { path: { provider_id: provider.id }, body: { purpose, to: signedInPage } })
        if (tab) tab.location.href = address
        else location.assign(address)
      } catch (e) {
        tab?.close()
        throw e
      }
    },
  })
}

type Props = {
  providers: Provider[]
  purpose: 'sign_in' | 'confirm'
  /** Where it ends. Without it, it happens in another tab, and `onDone` is called. */
  to?: string
  onDone?: () => void
  /** What stands below, if there is another way. */
  children?: ReactNode
}

/** A button for each provider. */
export function SignOnButtons({ providers, purpose, to, onDone, children }: Props) {
  const here = useSignOn(purpose, to ?? '/')
  const beside = useSignOnBeside(purpose, onDone)
  const go = to === undefined ? beside : here
  if (!providers.length) return children
  return (
    <>
      <div className="mt-6 grid gap-2">
        {providers.map(p => (
          <button
            key={p.id}
            type="button"
            className={`${buttonLooks.normal} min-h-control-form`}
            aria-busy={(go.isPending && go.variables.id === p.id) || undefined}
            onClick={() => go.isPending || go.mutate(p)}
          >
            <FormattedMessage id={purpose === 'confirm' ? 'sign_on.confirm' : 'sign_on.action'} values={{ provider: p.name }} />
          </button>
        ))}
      </div>
      {/* Always there, because a screen reader reads out only what changes in an area that it knows. */}
      <div role="alert" className="*:items-start *:px-0 *:pt-3 *:pb-0">{go.error && <Wrong><Reason fault={go.error} /></Wrong>}</div>
      {children && (
        <>
          <p className="mt-6 text-muted">
            <FormattedMessage id="sign_on.or" />
          </p>
          {children}
        </>
      )}
    </>
  )
}

const problems = ['again', 'busy', 'internal', 'invalid', 'not_fresh', 'other_person', 'refused', 'taken', 'unknown', 'unreachable'] as const

/** Why a sign-in through a provider did not work. The server puts it into the address. */
export function SignOnProblem({ problem }: { problem?: string }) {
  const known = problems.find(p => p === problem)
  return (
    known && (
      <div role="alert" className="*:items-start *:px-0 *:pt-3 *:pb-0">
        <Wrong>
          <FormattedMessage id={`sign_on.problem.${known}`} />
        </Wrong>
      </div>
    )
  )
}
