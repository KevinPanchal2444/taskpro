import type { ReactNode } from 'react'
import { FormattedMessage, useIntl } from 'react-intl'
import { Area } from '../api/Area'
import type { Asked } from '../api/live/lists'
import { Head } from '../features/account'
import { NewTaskButton } from '../features/commands'
import { FilterBar } from '../features/filter'
import { View, Views } from '../features/navigation'
import { maySettle } from '../features/projects/rights'
import { SaveAs } from '../features/views'
import { useProject } from './useProject'

/** The head of a project, and below it its tasks as a board or as a list, or its bin. */
export function ProjectTasks({ isBin, asked, children }: { isBin?: boolean; /** What the board or the list asks for. */ asked?: (project: string) => Asked; children: (place: ReturnType<typeof useProject>) => ReactNode }) {
  const { formatMessage } = useIntl()
  const { workspace, project } = useProject()
  const params = { slug: workspace.slug, key: project.key }
  const here = '/w/$slug/p/$key'
  return (
    <>
      <Head title={isBin ? formatMessage({ id: 'bin.title' }, { name: project.name }) : project.name}>
        <Views name={formatMessage({ id: 'project.views' })}>
          <View to={here} params={params} search={old => ({ ...old, layout: undefined })}>
            <FormattedMessage id="project.board" />
          </View>
          <View to={here} params={params} search={old => ({ ...old, layout: 'list' })}>
            <FormattedMessage id="project.list" />
          </View>
          <View to={here} params={params} search={old => ({ ...old, layout: 'calendar' })}>
            <FormattedMessage id="project.calendar" />
          </View>
          <View to="/w/$slug/p/$key/bin" params={params}>
            <FormattedMessage id="bin.name" />
          </View>
          <View icon="gear" name={formatMessage({ id: 'project.settings' })} to={maySettle(project) ? '/w/$slug/p/$key/settings/general' : '/w/$slug/p/$key/settings/people'} params={params}>
            <FormattedMessage id="workspace.settings" />
          </View>
        </Views>
        {project.permissions.includes('tasks.create') && !isBin && <NewTaskButton />}
      </Head>
      {asked && (
        <Area failed={<FormattedMessage id="tasks.failed" />} loading={null}>
          <FilterBar key={project.id} workspace={workspace} project={project} asked={asked(project.id)}>
            <SaveAs workspace={workspace} project={project} />
          </FilterBar>
        </Area>
      )}
      <Area failed={<FormattedMessage id="tasks.failed" />}>{children({ workspace, project })}</Area>
    </>
  )
}
