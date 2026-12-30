import '../i18n/lists'
import { askList } from '../features/list/columns'
import { List } from '../features/list/List'
import { useShown } from '../features/tasks'
import { ProjectTasks } from './ProjectTasks'

export function ProjectList() {
  const { shown } = useShown()
  return <ProjectTasks asked={id => askList(id, shown)}>{place => <List key={place.project.id} name={place.project.name} {...place} />}</ProjectTasks>
}
