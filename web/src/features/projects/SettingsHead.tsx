import type { ReactNode } from 'react'
import { FormattedMessage, useIntl } from 'react-intl'
import type { ProjectBody, WorkspaceBody } from '../../api/gen/types'
import { Head } from '../account'
import { View, Views } from '../navigation'
import { maySettle } from './rights'

type Props = { workspace: WorkspaceBody; project: ProjectBody; page: 'general' | 'people' | 'statuses' | 'fields' | 'webhooks' | 'export'; children?: ReactNode }

/** The head of the settings of a project, with the way between them and back to the project. */
export function SettingsHead({ workspace: { slug }, project, page, children }: Props) {
  const { formatMessage } = useIntl()
  const { key, name } = project
  const params = { slug, key }
  return (
    <Head title={formatMessage({ id: `project.settings.${page}.title` }, { name })}>
      <Views name={formatMessage({ id: 'project.settings' })}>
        <View icon="caret-left" to="/w/$slug/p/$key" params={params}>
          <FormattedMessage id="project.back" />
        </View>
        {maySettle(project) && (
          <View to="/w/$slug/p/$key/settings/general" params={params}>
            <FormattedMessage id="project.settings.general" />
          </View>
        )}
        <View to="/w/$slug/p/$key/settings/people" params={params}>
          <FormattedMessage id="people.title" />
        </View>
        {project.permissions.includes('project.manage') && (
          <>
            <View to="/w/$slug/p/$key/settings/statuses" params={params}>
              <FormattedMessage id="project.settings.statuses" />
            </View>
            <View to="/w/$slug/p/$key/settings/fields" params={params}>
              <FormattedMessage id="project.settings.fields" />
            </View>
            <View to="/w/$slug/p/$key/settings/webhooks" params={params}>
              <FormattedMessage id="webhooks.title" />
            </View>
          </>
        )}
        {project.permissions.includes('project.export') && (
          <View to="/w/$slug/p/$key/settings/export" params={params}>
            <FormattedMessage id="export.title" />
          </View>
        )}
      </Views>
      {children}
    </Head>
  )
}
