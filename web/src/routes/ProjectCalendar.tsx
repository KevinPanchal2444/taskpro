import '../i18n/lists'
import { Calendar } from '../features/calendar/Calendar'
import { askCalendar } from '../features/calendar/days'
import { useShown, useToday } from '../features/tasks'
import { ProjectTasks } from './ProjectTasks'

export function ProjectCalendar() {
  const { shown } = useShown()
  const today = useToday()
  return <ProjectTasks asked={id => askCalendar(id, shown, today).dated}>{place => <Calendar key={place.project.id} {...place} />}</ProjectTasks>
}
