import { ProjectGeneral as General } from '../features/projects/General'
import { maySettle } from '../features/projects/rights'
import { Missing } from '../ui/Missing'
import { useProject } from './useProject'

export function ProjectGeneral() {
  const { workspace, project } = useProject()
  return maySettle(project) ? <General key={project.id} workspace={workspace} project={project} /> : <Missing />
}
