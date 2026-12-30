import '../i18n/lists'
import { Bin } from '../features/bin/Bin'
import { ProjectTasks } from './ProjectTasks'

export const ProjectBin = () => <ProjectTasks isBin>{place => <Bin key={place.project.id} {...place} />}</ProjectTasks>
