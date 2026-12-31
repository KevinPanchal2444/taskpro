import { useParams } from '@tanstack/react-router'
import { Import, Imports } from '../features/imports'
import { Missing } from '../ui/Missing'
import { useWorkspace } from './useWorkspace'

export function WorkspaceImports() {
  const workspace = useWorkspace()
  return workspace.permissions.includes('imports.run') ? <Imports key={workspace.id} workspace={workspace} /> : <Missing />
}

export function WorkspaceImport() {
  const workspace = useWorkspace()
  const { id } = useParams({ from: '/w/$slug/settings/import/$id' })
  return workspace.permissions.includes('imports.run') ? <Import key={id} workspace={workspace} id={id} /> : <Missing />
}
