import { Board } from '../features/board/Board'
import { ProjectTasks } from './ProjectTasks'

export const ProjectBoard = () => <ProjectTasks>{place => <Board key={place.project.id} {...place} />}</ProjectTasks>
