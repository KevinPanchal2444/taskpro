import '../../i18n/settings'
import type { ReactNode } from 'react'
import { FormattedMessage, useIntl } from 'react-intl'
import type { WorkspaceBody } from '../../api/gen/types'
import { Head } from '../account'
import { View, Views } from '../navigation'
import { settingsFor, type SettingsPage } from './pages'

const titles = {
  general: 'workspace.general',
  roles: 'roles.title',
  types: 'workspace.types',
  fields: 'workspace.fields',
  webhooks: 'webhooks.title',
  import: 'import.title',
  export: 'export.title',
  audit: 'audit.title',
} as const satisfies Record<SettingsPage, string>

/** The head of the settings of a workspace, with the way between them. */
export function SettingsHead({ workspace, children }: { workspace: WorkspaceBody; children?: ReactNode }) {
  const { formatMessage } = useIntl()
  const name = formatMessage({ id: 'workspace.settings' })
  return (
    <Head title={name}>
      <Views name={name}>
        {settingsFor(workspace).map(page => (
          <View key={page} to={`/w/$slug/settings/${page}`} params={{ slug: workspace.slug }}>
            <FormattedMessage id={titles[page]} />
          </View>
        ))}
      </Views>
      {children}
    </Head>
  )
}
