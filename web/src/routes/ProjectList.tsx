import '../i18n/lists'
import { useSearch } from '@tanstack/react-router'
import { askList } from '../features/list/columns'
import { List } from '../features/list/List'
import { ProjectTasks } from './ProjectTasks'

export function ProjectList() {
  const shown = useSearch({ from: '/w/$slug/p/$key/' })
  return <ProjectTasks asked={id => askList(id, shown)}>{place => <List key={place.project.id} {...place} />}</ProjectTasks>
}
