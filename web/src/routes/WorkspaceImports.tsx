import { Imports } from '../features/imports/Imports'
import { Missing } from '../ui/Missing'
import { useWorkspace } from './useWorkspace'

export function WorkspaceImports() {
  const workspace = useWorkspace()
  return workspace.permissions.includes('imports.run') ? <Imports key={workspace.id} workspace={workspace} /> : <Missing />
}
