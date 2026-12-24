import { General } from '../features/workspaces'
import { Missing } from '../ui/Missing'
import { useWorkspace } from './useWorkspace'

export function WorkspaceGeneral() {
  const workspace = useWorkspace()
  return workspace.permissions.includes('workspace.manage') ? <General key={workspace.id} workspace={workspace} /> : <Missing />
}
