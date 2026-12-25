import { Outlet } from '@tanstack/react-router'
import { FormattedMessage, useIntl } from 'react-intl'
import { Area } from '../api/Area'
import { Head } from '../features/account'
import { View, Views } from '../features/navigation'
import { WhoSees } from '../features/projects'
import { MarginPart } from '../ui/small'
import { useProject } from './useProject'

export const Project = Outlet

/** Until the board comes. */
export function ProjectStart() {
  const { formatMessage } = useIntl()
  const { workspace, project } = useProject()
  const params = { slug: workspace.slug, key: project.key }
  return (
    <>
      <Head title={project.name}>
        <Views name={formatMessage({ id: 'project.settings' })}>
          <View icon="gear" to={project.permissions.includes('project.manage') ? '/w/$slug/p/$key/settings/general' : '/w/$slug/p/$key/settings/people'} params={params}>
            <FormattedMessage id="project.settings" />
          </View>
        </Views>
      </Head>
      <Area failed={<FormattedMessage id="people.failed" />}>
        <MarginPart margin={<FormattedMessage id="project.access" />} as="div">
          <p className="max-w-[40rem] px-2 wrap-anywhere pt-[0.625rem] max-medium:px-4 max-medium:pt-0">
            <WhoSees workspace={workspace} project={project} />
          </p>
        </MarginPart>
      </Area>
    </>
  )
}
