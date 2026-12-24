import { People } from '../features/people'
import { Missing } from '../ui/Missing'
import { useWorkspace } from './useWorkspace'

export function WorkspacePeople() {
  const workspace = useWorkspace()
  return workspace.permissions.includes('members.read') ? <People key={workspace.id} workspace={workspace} /> : <Missing />
}
