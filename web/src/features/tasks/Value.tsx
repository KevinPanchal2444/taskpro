import type { ReactNode } from 'react'
import { FormattedMessage } from 'react-intl'
import type { ProjectBody, TaskItem } from '../../api/gen/types'
import { Day } from '../../ui/Moment'
import { PriorityMark } from '../../ui/Priority'
import { Face, SwatchLabel } from '../../ui/small'
import { StatusBox } from '../../ui/StatusBox'
import { Due, isFinished, Labels } from './facts'
import type { MenuField } from './FieldMenu'
import type { Words } from './useWords'

type Of = { task: TaskItem; project: ProjectBody; words: Words }

/** A field of a task as it is shown in a list and in the task, or nothing if it is empty. `isLine`: nothing may stand below. */
export function valueOf(field: MenuField, { task, project, words }: Of, isLine?: boolean): ReactNode {
  const status = project.statuses.find(s => s.id === task.status_id)
  switch (field) {
    case 'status_id':
      return (
        status && (
          <>
            <StatusBox category={status.category} colour={status.color} />
            <span className="truncate">{status.name}</span>
          </>
        )
      )
    case 'priority':
      return task.priority > 0 && <PriorityMark priority={task.priority} />
    case 'assignee_id': {
      if (!task.assignee_id) return null
      const person = words.people.get(task.assignee_id)
      const name = person?.name ?? '?'
      return (
        <>
          <Face name={name} picture={person?.picture} />
          <span className="truncate">{name}</span>
          {!person?.active && (
            <span className="shrink-0 text-small text-muted">
              <FormattedMessage id="task.assignee.gone" />
            </span>
          )}
        </>
      )
    }
    case 'label_ids':
      return task.label_ids.length > 0 && <Labels ids={task.label_ids} words={words} isLine={isLine} />
    case 'type_id': {
      const type = words.types.get(task.type_id)
      return type && <SwatchLabel name={type.name} colour={type.color} icon={type.icon} />
    }
    case 'start_date':
      return task.start_date && <Day day={task.start_date} />
    case 'due_date':
      return task.due_date && <Due day={task.due_date} isDone={isFinished(status?.category)} />
  }
}
