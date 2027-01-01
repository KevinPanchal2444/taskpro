import type { ReactNode } from 'react'
import { FormattedMessage, useIntl } from 'react-intl'
import type { WorkspaceBody } from '../../api/gen/types'
import { Head } from '../account'
import { View, Views } from '../navigation'

/** The head of the settings of a workspace, with the way between them. */
export function SettingsHead({ workspace: { slug, permissions }, children }: { workspace: WorkspaceBody; children?: ReactNode }) {
  const { formatMessage } = useIntl()
  const name = formatMessage({ id: 'workspace.settings' })
  return (
    <Head title={name}>
      <Views name={name}>
        {permissions.includes('workspace.manage') && (
          <View to="/w/$slug/settings/general" params={{ slug }}>
            <FormattedMessage id="workspace.general" />
          </View>
        )}
        {permissions.includes('types.manage') && (
          <View to="/w/$slug/settings/types" params={{ slug }}>
            <FormattedMessage id="workspace.types" />
          </View>
        )}
        {permissions.includes('fields.manage') && (
          <View to="/w/$slug/settings/fields" params={{ slug }}>
            <FormattedMessage id="workspace.fields" />
          </View>
        )}
        {permissions.includes('webhooks.manage') && (
          <View to="/w/$slug/settings/webhooks" params={{ slug }}>
            <FormattedMessage id="webhooks.title" />
          </View>
        )}
        {permissions.includes('imports.run') && (
          <View to="/w/$slug/settings/import" params={{ slug }}>
            <FormattedMessage id="import.title" />
          </View>
        )}
        {(permissions.includes('workspace.export') || permissions.includes('audit.read')) && (
          <View to="/w/$slug/settings/export" params={{ slug }}>
            <FormattedMessage id="export.title" />
          </View>
        )}
      </Views>
      {children}
    </Head>
  )
}
