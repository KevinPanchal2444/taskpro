import '../../i18n/lists'
import { useSuspenseQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { FormattedMessage } from 'react-intl'
import type { ViewItem, WorkspaceBody } from '../../api/gen/types'
import { queries } from '../../api/queries'
import { MarginPart, rowWidthClass } from '../../ui/small'
import { ViewActions } from './Views'

const rowClass = `${rowWidthClass} flex min-h-[3rem] items-center gap-3 rounded-control px-2 [transition:background_var(--time-quick)] hover:bg-hover max-medium:rounded-none max-medium:py-1 max-medium:ps-4 max-medium:pe-1`

/** All of them, on the page with the projects. */
export function SavedViews({ workspace }: { workspace: WorkspaceBody }) {
  const { data: views } = useSuspenseQuery(queries.views(workspace.id))
  if (!workspace.permissions.includes('views.own') && !views.length) return null
  return (
    <MarginPart margin={<FormattedMessage id="navigation.views" />}>
      {views.map(v => (
        <Row key={v.id} workspace={workspace} view={v} />
      ))}
      {workspace.permissions.includes('views.own') && (
        <li className="px-2 py-2 max-medium:px-4">
          <Link to="/w/$slug/views/$id" params={{ slug: workspace.slug, id: 'new' }} className="text-link">
            <FormattedMessage id="view.new" />
          </Link>
        </li>
      )}
    </MarginPart>
  )
}

function Row({ workspace, view }: { workspace: WorkspaceBody; view: ViewItem }) {
  const { data: projects } = useSuspenseQuery(queries.projects(workspace.id))
  const { data: people } = useSuspenseQuery(queries.people(workspace.id))
  const { data: me } = useSuspenseQuery(queries.me)
  const project = projects.find(p => p.id === view.project_id)?.name
  const owner = people.find(p => p.id === view.owner_id)?.name
  return (
    <li className={rowClass} data-person-row>
      <span className="flex min-w-0 flex-1 items-center gap-x-4 max-medium:flex-col max-medium:items-start">
        <Link
          to="/w/$slug/views/$id"
          params={{ slug: workspace.slug, id: view.id }}
          className="min-w-0 flex-1 font-[500] text-inherit no-underline hover:underline max-medium:wrap-anywhere medium:truncate"
          title={view.name}
        >
          {view.name}
        </Link>
        <span className="flex max-w-full min-w-0 flex-wrap gap-x-4 text-muted *:min-w-0 *:wrap-anywhere max-medium:text-small">
          {view.project_id ? project && <span>{project}</span> : <span><FormattedMessage id="view.across" /></span>}
          {view.shared && (
            <span>
              {view.owner_id === me.id || !owner ? <FormattedMessage id="view.is_shared" /> : <FormattedMessage id="view.shared_by" values={{ name: owner }} />}
            </span>
          )}
        </span>
      </span>
      <ViewActions workspace={workspace} view={view} />
    </li>
  )
}
