import '../i18n/settings'
import '../i18n/work'
import { Types } from '../features/workspaces/Types'
import { Missing } from '../ui/Missing'
import { useWorkspace } from './useWorkspace'

export function WorkspaceTypes() {
  const workspace = useWorkspace()
  return workspace.permissions.includes('types.manage') ? <Types key={workspace.id} workspace={workspace} /> : <Missing />
}
