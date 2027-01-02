import '../i18n/account'
import '../i18n/people'
import { useSuspenseQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { FormattedMessage, useIntl } from 'react-intl'
import { queries } from '../api/queries'
import { buttonLooks } from '../ui/Button'
import { Icon } from '../ui/Icon'
import { Entrance, entranceTextClass } from './Entrance'

/** The choice for whoever belongs to several workspaces, or to none. With one, the start leads straight to it. */
export function Start() {
  const { workspaces, can_create_workspaces } = useSuspenseQuery(queries.me).data
  return (
    <Entrance title={useIntl().formatMessage({ id: 'start.title' })}>
      {workspaces.length ? (
        <ul className="-mx-2 mt-4 mb-6">
          {workspaces.map(w => (
            <li key={w.id}>
              <Link
                to="/w/$slug"
                params={{ slug: w.slug }}
                className="flex min-h-[3rem] items-center gap-3 rounded-control px-2 text-inherit no-underline hover:bg-hover"
              >
                <Icon name="house" className="text-[1.125rem] text-muted" />
                <span className="min-w-0 flex-1 font-[500]">{w.name}</span>
                <span className="text-muted">
                  {w.custom_role ? w.custom_role.name : <FormattedMessage id={`role.${w.role}`} />}
                </span>
              </Link>
            </li>
          ))}
        </ul>
      ) : (
        <p className={`${entranceTextClass} mb-6`}>
          <FormattedMessage id={can_create_workspaces ? 'workspace.none.new' : 'workspace.none'} />
        </p>
      )}
      <p className="flex flex-wrap items-center justify-between gap-3">
        <Link to="/account/profile">
          <FormattedMessage id="account.title" />
        </Link>
        {can_create_workspaces && (
          <Link to="/w/new" className={buttonLooks.normal}>
            <FormattedMessage id="workspace.new" />
          </Link>
        )}
      </p>
    </Entrance>
  )
}
