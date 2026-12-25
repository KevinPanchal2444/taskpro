import { ProjectPeople as People } from '../features/projects/ProjectPeople'
import { useProject } from './useProject'

export function ProjectPeople() {
  const { workspace, project } = useProject()
  return <People key={project.id} workspace={workspace} project={project} />
}
