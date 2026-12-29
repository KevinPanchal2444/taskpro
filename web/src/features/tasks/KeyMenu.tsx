import '../../i18n/work'
import { useSuspenseQuery } from '@tanstack/react-query'
import { useEffect } from 'react'
import { queries } from '../../api/queries'
import { FieldMenu, type MenuField } from './FieldMenu'
import { useChangeTask } from './useChangeTask'
import { useTask } from './useTask'
import { useWords } from './useWords'

type Props = { workspace: string; task: string; field: MenuField; /** Where the task or the field is drawn. */ place: DOMRect; onClosed: () => void }

/** The menu of a field, opened by its letter for a task that may not even show this field, such as a card. */
export function KeyMenu({ workspace, task: id, field, place, onClosed }: Props) {
  const task = useTask(workspace, id)
  const { data: project } = useSuspenseQuery(queries.project(workspace, task.project_id))
  const words = useWords(workspace)
  const change = useChangeTask(workspace, project, words)
  const mayEdit = !task.deleted_at && project.permissions.includes('tasks.edit')
  useEffect(() => {
    if (!mayEdit) onClosed()
  }, [mayEdit, onClosed])
  if (!mayEdit) return null
  const { left, top, width, height } = place
  const trigger = <span className="pointer-events-none fixed" style={{ left, top, width, height }} />
  return <FieldMenu {...{ field, task, project, words, workspace, trigger, onClosed }} onChange={change} isOpenAtFirst />
}
