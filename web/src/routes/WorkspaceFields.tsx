import '../i18n/settings'
import '../i18n/work'
import { ExtraFields } from '../features/workspaces/ExtraFields'
import { Missing } from '../ui/Missing'
import { useWorkspace } from './useWorkspace'

export function WorkspaceFields() {
  const workspace = useWorkspace()
  return workspace.permissions.includes('fields.manage') ? <ExtraFields key={workspace.id} workspace={workspace} /> : <Missing />
}
