import { useParams } from '@tanstack/react-router'
import { AccessOf, Roles } from '../features/roles'
import { SettingsHead } from '../features/workspaces'
import { Missing } from '../ui/Missing'
import { useWorkspace } from './useWorkspace'

export function WorkspaceRoles() {
  const workspace = useWorkspace()
  if (!workspace.permissions.includes('roles.manage')) return <Missing />
  return (
    <>
      <SettingsHead workspace={workspace} />
      <Roles key={workspace.id} workspace={workspace} />
    </>
  )
}

export function WorkspacePerson() {
  const workspace = useWorkspace()
  const { id } = useParams({ from: '/w/$slug/settings/people/$id' })
  return workspace.permissions.includes('members.manage') ? <AccessOf key={id} workspace={workspace} person={id} /> : <Missing />
}
