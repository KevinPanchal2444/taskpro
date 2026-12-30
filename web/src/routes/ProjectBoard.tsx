import '../i18n/lists'
import { Board } from '../features/board/Board'
import { askBoard } from '../features/board/columns'
import { useShown } from '../features/tasks'
import { ProjectTasks } from './ProjectTasks'

export function ProjectBoard() {
  const { finished, filter } = useShown().shown
  return <ProjectTasks asked={id => askBoard(id, finished === 'all', filter)}>{place => <Board key={place.project.id} {...place} />}</ProjectTasks>
}
