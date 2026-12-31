import { useParams } from '@tanstack/react-router'
import { Import } from '../features/imports/Import'
import { Missing } from '../ui/Missing'
import { useWorkspace } from './useWorkspace'

export function WorkspaceImport() {
  const workspace = useWorkspace()
  const { id } = useParams({ from: '/w/$slug/settings/import/$id' })
  return workspace.permissions.includes('imports.run') ? <Import key={id} workspace={workspace} id={id} /> : <Missing />
}
