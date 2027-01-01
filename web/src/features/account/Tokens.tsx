import '../../i18n/account'
import { queryOptions, useSuspenseQuery } from '@tanstack/react-query'
import { useState } from 'react'
import { FormattedMessage, useIntl } from 'react-intl'
import { ask } from '../../api/ask'
import type { TokenItem } from '../../api/gen/types'
import { useDialog } from '../../api/useDialog'
import { Button } from '../../ui/Button'
import { Moment } from '../../ui/Moment'
import { MarginPart, rowWidthClass } from '../../ui/small'

// Not among the other queries, which every page loads.
export const tokens = queryOptions({ queryKey: ['me', 'tokens'], queryFn: ({ signal }) => ask('GET /me/tokens', { signal }) })

/** What the scripts of this person sign in with. */
export function Tokens() {
  const { formatMessage } = useIntl()
  const { items } = useSuspenseQuery(tokens).data
  const [open, setOpen] = useState<'new' | 'revoke'>()
  const [token, setToken] = useState<TokenItem>()
  const adding = useDialog(() => import('./TokenDialogs').then(m => m.NewToken))
  const revoking = useDialog(() => import('./TokenDialogs').then(m => m.RevokeToken))
  const close = () => setOpen(undefined)
  return (
    <MarginPart margin={<FormattedMessage id="tokens.title" />} as="div">
      <div className="max-w-[40rem] px-2 max-medium:px-4">
        <p>
          <FormattedMessage id="tokens.text" values={{ page: words => <a href="/api/docs">{words}</a> }} />
        </p>
      </div>
      <ul className="mt-2">
        {items.map(t => (
          <li key={t.id} className={`${rowWidthClass} flex min-h-[3rem] items-center gap-3 px-2 py-1 max-medium:px-4`}>
            <span className="min-w-0 flex-1 wrap-anywhere">
              {t.name}
              <span className="block text-muted">
                <FormattedMessage id="tokens.about" values={{ workspace: t.workspace, scope: formatMessage({ id: `tokens.scope.${t.scope}` }) }} />{' '}
                <FormattedMessage id={t.works ? 'tokens.until' : 'tokens.ended'} values={{ when: <Moment at={t.expires_at} /> }} />{' '}
                {t.last_used_on ? <FormattedMessage id="tokens.used" values={{ when: <Day on={t.last_used_on} /> }} /> : <FormattedMessage id="tokens.unused" />}
              </span>
            </span>
            <Button
              data-token={t.id}
              aria-label={formatMessage({ id: 'tokens.revoke.this' }, { name: t.name })}
              working={revoking.isLoading && token?.id === t.id}
              onClick={() => {
                setToken(t)
                setOpen('revoke')
                void revoking.load()
              }}
            >
              <FormattedMessage id="tokens.revoke" />
            </Button>
          </li>
        ))}
      </ul>
      <div className="mt-2 px-2 max-medium:px-4">
        <Button
          data-new-token
          working={adding.isLoading}
          onClick={() => {
            setOpen('new')
            void adding.load()
          }}
        >
          <FormattedMessage id="tokens.new" />
        </Button>
      </div>
      {adding.show({ open: open === 'new', onClose: close })}
      {token && revoking.show({ token, open: open === 'revoke', onClose: close })}
    </MarginPart>
  )
}

/** A day of the calendar, which is the same everywhere. */
function Day({ on }: { on: string }) {
  const { formatDate } = useIntl()
  return <time dateTime={on}>{formatDate(on, { dateStyle: 'medium', timeZone: 'UTC' })}</time>
}
