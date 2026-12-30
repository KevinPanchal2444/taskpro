import '../i18n/lists'
import { useSearch } from '@tanstack/react-router'
import { Board } from '../features/board/Board'
import { askBoard } from '../features/board/columns'
import { ProjectTasks } from './ProjectTasks'

export function ProjectBoard() {
  const { finished, filter } = useSearch({ from: '/w/$slug/p/$key/' })
  return <ProjectTasks asked={id => askBoard(id, finished === 'all', filter)}>{place => <Board key={place.project.id} {...place} />}</ProjectTasks>
}
