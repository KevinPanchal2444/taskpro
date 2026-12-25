import { FormattedMessage, useIntl } from 'react-intl'
import { Area } from '../api/Area'
import { Head } from '../features/account'
import { Board } from '../features/board/Board'
import { View, Views } from '../features/navigation'
import { maySettle } from '../features/projects/rights'
import { useProject } from './useProject'

export function ProjectBoard() {
  const { formatMessage } = useIntl()
  const { workspace, project } = useProject()
  const params = { slug: workspace.slug, key: project.key }
  return (
    <>
      <Head title={project.name}>
        <Views name={formatMessage({ id: 'project.views' })}>
          <View icon="gear" to={maySettle(project) ? '/w/$slug/p/$key/settings/general' : '/w/$slug/p/$key/settings/people'} params={params}>
            <FormattedMessage id="project.settings" />
          </View>
        </Views>
      </Head>
      <Area failed={<FormattedMessage id="tasks.failed" />}>
        <Board key={project.id} workspace={workspace} project={project} />
      </Area>
    </>
  )
}
