import '../i18n/projects'
import '../i18n/work'
import { Projects as All } from '../features/projects/Projects'
import { useWorkspace } from './useWorkspace'

export function Projects() {
  const workspace = useWorkspace()
  return <All key={workspace.id} workspace={workspace} />
}
