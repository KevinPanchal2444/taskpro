import '../i18n/settings'
import { UsedFields } from '../features/projects/UsedFields'
import { Missing } from '../ui/Missing'
import { useProject } from './useProject'

export function ProjectFields() {
  const { workspace, project } = useProject()
  return project.permissions.includes('project.manage') ? <UsedFields key={project.id} workspace={workspace} project={project} /> : <Missing />
}
