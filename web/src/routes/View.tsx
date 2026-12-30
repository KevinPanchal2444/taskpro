import '../i18n/lists'
import '../i18n/projects'
import '../i18n/work'
import { useSuspenseQuery } from '@tanstack/react-query'
import { useNavigate, useParams } from '@tanstack/react-router'
import { useMemo } from 'react'
import { FormattedMessage, useIntl } from 'react-intl'
import { Area } from '../api/Area'
import type { Asked } from '../api/live/lists'
import type { ProjectBody, ViewItem, WorkspaceBody } from '../api/gen/types'
import { queries } from '../api/queries'
import { Head } from '../features/account'
import { FilterBar } from '../features/filter'
import { View, Views } from '../features/navigation'
import { ShownFrom, useShown, type Kept } from '../features/tasks'
import { keptOf, SaveAs, SaveChanges, ViewActions } from '../features/views'
import { Missing } from '../ui/Missing'
import { later } from './later'
import { useWorkspace } from './useWorkspace'

const ViewBoard = later(() => import('./ViewBoard'), 'ViewBoard')
const ViewCalendar = later(() => import('./ViewCalendar'), 'ViewCalendar')
const ViewList = later(() => import('./ViewList'), 'ViewList')

/** What a new one begins with: a list of everything that is to be done, from every project. */
const fresh: Kept = { layout: 'list', filter: [{ field: 'status_category', op: 'not_in', values: ['done', 'cancelled'] }] }

/** A saved view. What somebody changes stands in the address until it is saved. */
export function SavedView() {
  const workspace = useWorkspace()
  const { id } = useParams({ from: '/w/$slug/views/$id' })
  const { data } = useSuspenseQuery(queries.views(workspace.id))
  const view = data.find(v => v.id === id)
  const kept = useMemo(() => (view ? keptOf(view) : fresh), [view])
  if (!view && (id !== 'new' || !workspace.permissions.includes('views.own'))) return <Missing />
  return (
    <ShownFrom key={id} value={kept}>
      {view?.project_id ? <InProject workspace={workspace} view={view} id={view.project_id} /> : <Page workspace={workspace} view={view} />}
    </ShownFrom>
  )
}

function InProject({ id, ...rest }: { workspace: WorkspaceBody; view: ViewItem; id: string }) {
  const { data: project } = useSuspenseQuery(queries.project(rest.workspace.id, id))
  return <Page project={project} {...rest} />
}

export type PageOf = { workspace: WorkspaceBody; project?: ProjectBody; name: string; bar: (asked: Asked) => React.ReactNode }

function Page({ workspace, project, view }: { workspace: WorkspaceBody; project?: ProjectBody; view?: ViewItem }) {
  const { formatMessage } = useIntl()
  const navigate = useNavigate()
  const { shown, to } = useShown()
  const name = view?.name ?? formatMessage({ id: 'view.new' })
  const slug = workspace.slug
  const leave = () => (project ? navigate({ to: '/w/$slug/p/$key', params: { slug, key: project.key } }) : navigate({ to: '/w/$slug/projects', params: { slug } }))
  const bar = (asked: Asked) => (
    <Area failed={<FormattedMessage id="tasks.failed" />} loading={null}>
      <FilterBar workspace={workspace} project={project} asked={asked}>
        {view ? <SaveChanges workspace={workspace} project={project} view={view} /> : <SaveAs workspace={workspace} always />}
      </FilterBar>
    </Area>
  )
  const Content = shown.layout === 'calendar' ? ViewCalendar : shown.layout || !project ? ViewList : ViewBoard
  return (
    <>
      <Head title={name}>
        <Views name={formatMessage({ id: 'view.layout' })}>
          {project && (
            <View to="." search={to({ layout: undefined })}>
              <FormattedMessage id="project.board" />
            </View>
          )}
          <View to="." search={to({ layout: 'list' })}>
            <FormattedMessage id="project.list" />
          </View>
          <View to="." search={to({ layout: 'calendar' })}>
            <FormattedMessage id="project.calendar" />
          </View>
        </Views>
        {view && <ViewActions workspace={workspace} view={view} onDeleted={leave} />}
      </Head>
      <Area failed={<FormattedMessage id="tasks.failed" />}>
        <Content {...{ workspace, project, name, bar }} />
      </Area>
    </>
  )
}
