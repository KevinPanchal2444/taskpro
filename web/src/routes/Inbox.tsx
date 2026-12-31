import '../i18n/inbox'
import '../i18n/work'
import { useNavigate, useSearch } from '@tanstack/react-router'
import { FormattedMessage, useIntl } from 'react-intl'
import { Area } from '../api/Area'
import { Head } from '../features/account'
import { Inbox as Told } from '../features/inbox/Inbox'
import { ReadAll } from '../features/inbox/ReadAll'
import { useWorkspace } from './useWorkspace'

/** What somebody was told in this workspace. */
export function Inbox() {
  const { formatMessage } = useIntl()
  const navigate = useNavigate()
  const workspace = useWorkspace()
  const { show } = useSearch({ from: '/w/$slug/inbox' })
  return (
    <>
      <Head title={formatMessage({ id: 'navigation.inbox' })}>
        <div role="group" aria-label={formatMessage({ id: 'inbox.show' })} className="ms-auto flex gap-[2px] print:hidden max-medium:order-last max-medium:-mx-3">
          {([undefined, 'all'] as const).map(s => (
            <button
              key={s ?? 'unread'}
              type="button"
              aria-pressed={show === s}
              className="min-h-control-list rounded-control px-3 font-[500] text-muted [transition:color_var(--time-quick)] hover:text-ink aria-pressed:bg-ink/8 aria-pressed:text-ink max-medium:min-h-[2.5rem]"
              onClick={() => void navigate({ to: '.', search: { show: s } })}
            >
              <FormattedMessage id={`inbox.show.${s ?? 'unread'}`} />
            </button>
          ))}
        </div>
        <ReadAll workspace={workspace.id} />
      </Head>
      <Area failed={<FormattedMessage id="inbox.failed" />}>
        <Told key={`${workspace.id} ${show}`} workspace={workspace} isAll={!!show} />
      </Area>
    </>
  )
}
