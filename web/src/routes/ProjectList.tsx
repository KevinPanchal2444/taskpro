import { List } from '../features/list/List'
import { ProjectTasks } from './ProjectTasks'

export const ProjectList = () => <ProjectTasks>{place => <List key={place.project.id} {...place} />}</ProjectTasks>
