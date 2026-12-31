import { Exports } from '../features/exports'
import { SettingsHead } from '../features/workspaces'
import { Missing } from '../ui/Missing'
import { useWorkspace } from './useWorkspace'

export function WorkspaceExport() {
  const workspace = useWorkspace()
  if (!workspace.permissions.some(p => p === 'workspace.export' || p === 'audit.read')) return <Missing />
  return (
    <>
      <SettingsHead workspace={workspace} />
      <Exports key={workspace.id} workspace={workspace} />
    </>
  )
}
