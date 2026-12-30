import { Calendar } from '../features/calendar/Calendar'
import { askCalendar } from '../features/calendar/days'
import { useShown, useToday } from '../features/tasks'
import type { PageOf } from './View'

export function ViewCalendar({ workspace, project, bar }: PageOf) {
  const { shown } = useShown()
  const today = useToday()
  return (
    <>
      {bar(askCalendar(project?.id, shown, today).dated)}
      <Calendar workspace={workspace} project={project} />
    </>
  )
}
