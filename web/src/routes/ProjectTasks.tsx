import type { ReactNode } from 'react'
import { FormattedMessage, useIntl } from 'react-intl'
import { Area } from '../api/Area'
import { Head } from '../features/account'
import { View, Views } from '../features/navigation'
import { maySettle } from '../features/projects/rights'
import { useProject } from './useProject'

/** The head of a project, and below it its tasks as a board or as a list. */
export function ProjectTasks({ children }: { children: (place: ReturnType<typeof useProject>) => ReactNode }) {
  const { formatMessage } = useIntl()
  const { workspace, project } = useProject()
  const params = { slug: workspace.slug, key: project.key }
  const here = '/w/$slug/p/$key'
  return (
    <>
      <Head title={project.name}>
        <Views name={formatMessage({ id: 'project.views' })}>
          <View to={here} params={params} search={old => ({ ...old, layout: undefined })}>
            <FormattedMessage id="project.board" />
          </View>
          <View to={here} params={params} search={old => ({ ...old, layout: 'list' })}>
            <FormattedMessage id="project.list" />
          </View>
          <View icon="gear" to={maySettle(project) ? '/w/$slug/p/$key/settings/general' : '/w/$slug/p/$key/settings/people'} params={params}>
            <FormattedMessage id="project.settings" />
          </View>
        </Views>
      </Head>
      <Area failed={<FormattedMessage id="tasks.failed" />}>{children({ workspace, project })}</Area>
    </>
  )
}
