import { Link } from '@tanstack/react-router'
import { memo, type ReactNode } from 'react'
import { FormattedMessage, useIntl } from 'react-intl'
import type { ProjectBody, TaskItem } from '../../api/gen/types'
import { Day, Moment } from '../../ui/Moment'
import { PriorityMark } from '../../ui/Priority'
import { Face, SwatchLabel } from '../../ui/small'
import { StatusBox } from '../../ui/StatusBox'
import { Assignee, Due, FieldMenu, isFinished, Labels, type Change, type Words } from '../tasks'
import { factsOf, type Column } from './columns'

const rowClass = 'absolute inset-x-0 top-0 grid items-center gap-x-2 border-be border-line px-3 hover:bg-hover'
const cellClass = 'flex h-full min-w-0 items-center rounded-control px-2'
const valueClass = `${cellClass} w-full gap-2 text-start [transition:background_var(--time-quick)] hover:bg-ink/7 data-[state=open]:bg-ink/7`

/** `isNew`: its menu opens now. Later it does so only when somebody presses it, also if the row was away meanwhile. */
export type Editing = { id: string; column: Column; isNew: boolean }
type Props = {
  workspace: string
  project: ProjectBody
  words: Words
  task: TaskItem
  columns: Column[]
  /** Its place in the whole list, for screen readers. */
  number: number
  top: number
  height: number
  template: string
  /** The column whose cell the tab key comes to. */
  stop?: Column
  editing?: Editing
  isOpen: boolean
  isNarrow: boolean
  mayEdit: boolean
  onChange: Change
}

// Remembered, because one of many changes while the others stay.
export const Row = memo(function Row({ task, columns, number, top, height, template, stop, editing, isOpen, isNarrow, mayEdit, ...rest }: Props) {
  const status = rest.project.statuses.find(s => s.id === task.status_id)
  const isDone = isFinished(status?.category)
  const { words } = rest
  const cells: Record<Column, () => ReactNode> = {
    key: () => <span className="truncate text-muted tabular-nums font-stretch-92%">{task.key}</span>,
    title: () => null,
    status: () =>
      status && (
        <>
          <StatusBox category={status.category} colour={status.color} />
          <span className="truncate">{status.name}</span>
        </>
      ),
    priority: () => task.priority > 0 && <PriorityMark priority={task.priority} />,
    assignee: () => {
      const person = task.assignee_id && (words.people.get(task.assignee_id)?.name ?? '?')
      return (
        person && (
          <>
            <Face name={person} />
            <span className="truncate">{person}</span>
          </>
        )
      )
    },
    labels: () => task.label_ids.length > 0 && <Labels ids={task.label_ids} words={words} isLine />,
    type: () => {
      const type = words.types.get(task.type_id)
      return type && <SwatchLabel name={type.name} colour={type.color} />
    },
    start_date: () => task.start_date && <Day day={task.start_date} />,
    due_date: () => task.due_date && <Due day={task.due_date} isDone={isDone} />,
    created_at: () => <Moment at={task.created_at} />,
    updated_at: () => <Moment at={task.updated_at} />,
  }
  const cell = (column: Column) => {
    const at = { 'data-cell': column, tabIndex: stop === column ? 0 : -1 }
    const { field } = factsOf(column)
    if (column === 'title') return <Title {...{ task, isOpen, at }}>{isNarrow && <Second {...{ task, isDone, words }} status={status?.name} />}</Title>
    if (!field || !mayEdit)
      return (
        <div className={cellClass} {...at}>
          {cells[column]() || <None />}
        </div>
      )
    const button = (
      <button type="button" className={valueClass} aria-haspopup="menu" {...at}>
        {cells[column]() || <None />}
      </button>
    )
    // The menu comes with the first press, because hundreds of them would make scrolling slow.
    return editing?.column === column ? <FieldMenu field={field} task={task} trigger={button} isOpenAtFirst={editing.isNew} {...rest} /> : button
  }
  return (
    <div role="row" aria-rowindex={number} data-row={task.id} aria-selected={isOpen} className={`${rowClass} ${isOpen ? 'bg-selected' : ''}`} style={{ height, gridTemplateColumns: template, translate: `0 ${top}px` }}>
      {columns.map(c => (
        <div key={c} role="gridcell" className="h-full min-w-0 py-[2px]">
          {cell(c)}
        </div>
      ))}
    </div>
  )
})

const None = () => (
  <span className="text-muted">
    <span aria-hidden="true">–</span>
    <span className="sr-only">
      <FormattedMessage id="task.field.none" />
    </span>
  </span>
)

function Title({ task, isOpen, at, children }: { task: TaskItem; isOpen: boolean; at: object; children: ReactNode }) {
  return (
    <Link
      to="."
      search={old => ({ ...old, task: task.key })}
      className={`${cellClass} no-underline text-inherit max-medium:flex-col max-medium:items-stretch max-medium:justify-center`}
      aria-current={isOpen || undefined}
      {...at}
    >
      <span className="truncate font-[500] max-medium:text-[1rem]" title={task.title}>
        {task.title}
      </span>
      {children}
    </Link>
  )
}

/** On narrow screens the rest stands below the title. */
function Second({ task, status, isDone, words }: { task: TaskItem; status?: string; isDone: boolean; words: Words }) {
  const { formatMessage } = useIntl()
  return (
    <span className="flex min-w-0 items-center gap-3 text-small text-muted">
      <span className="truncate tabular-nums font-stretch-92%">{task.key}</span>
      <span className="truncate">{status}</span>
      <span className="shrink-0 whitespace-nowrap empty:hidden">
        <Due day={task.due_date} isDone={isDone} />
      </span>
      <PriorityMark priority={task.priority} />
      <span className="ms-auto" title={formatMessage({ id: 'task.field.assignee_id' })}>
        <Assignee task={task} words={words} />
      </span>
    </span>
  )
}
