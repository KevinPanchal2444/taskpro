import { useQuery } from '@tanstack/react-query'
import { FormattedMessage } from 'react-intl'
import { ask } from '../../api/ask'
import type { ProviderItem } from '../../api/gen/types'
import { Reason } from '../../api/Reason'
import { Button, endsClass } from '../../ui/Button'
import { Dialog } from '../../ui/Dialog'
import { Icon } from '../../ui/Icon'

type Props = { provider: ProviderItem; open: boolean; onClose: () => void }

const problems = [
  'apart', 'blocked', 'certificate', 'no_answer', 'no_description', 'no_keys', 'other_name', 'sealed', 'slow', 'strange', 'unknown', 'wrong_secret',
] as const

/** Asks a provider for all that can be known without a sign-in, and says what to change there. */
export function TryProvider({ provider, open, onClose }: Props) {
  const back = () => document.querySelector<HTMLElement>(`[data-provider-menu="${provider.id}"]`)
  const tried = useQuery({
    queryKey: ['admin', 'providers', provider.id, 'test'],
    queryFn: async () => (await ask('POST /admin/providers/{id}/test', { path: { id: provider.id } })).checks,
    enabled: open,
    gcTime: 0,
    retry: false,
  })
  const isGood = tried.data?.every(c => !c.problem)
  return (
    <Dialog title={<FormattedMessage id="admin.try.title" values={{ name: provider.name }} />} open={open} onClose={onClose} returnTo={back}>
      <div role="status" aria-busy={tried.isFetching}>
        {tried.isFetching ? (
          <p className="mt-3 text-muted">
            <FormattedMessage id="admin.try.asking" />
          </p>
        ) : tried.error ? (
          <p className="mt-3">
            <Reason fault={tried.error} />
          </p>
        ) : (
          <>
            <ul className="mt-3 grid gap-3">
              {tried.data?.map(({ what, problem, detail }) => {
                const known = problems.find(p => p === problem) ?? 'unknown'
                return (
                  <li key={what} className="grid grid-cols-[auto_minmax(0,1fr)] gap-x-3">
                    <Icon name={problem ? 'warning' : 'check'} className={`mt-[0.1875rem] ${problem ? 'text-danger' : 'text-muted'}`} />
                    <span>
                      <FormattedMessage id={problem ? 'admin.try.wrong' : 'admin.try.right'} values={{ what: <FormattedMessage id={`admin.try.${what}`} /> }} />
                      {problem && (
                        <span className="block wrap-anywhere text-muted">
                          <FormattedMessage id={`admin.try.problem.${known}`} values={{ detail }} />
                        </span>
                      )}
                    </span>
                  </li>
                )
              })}
            </ul>
            {isGood && (
              <p className="mt-4">
                <FormattedMessage id="admin.try.next" />
              </p>
            )}
          </>
        )}
      </div>
      <div className={endsClass}>
        <Button working={tried.isFetching} onClick={() => tried.refetch()}>
          <FormattedMessage id="admin.try.again" />
        </Button>
        <Button kind="main" onClick={onClose}>
          <FormattedMessage id="action.close" />
        </Button>
      </div>
    </Dialog>
  )
}
