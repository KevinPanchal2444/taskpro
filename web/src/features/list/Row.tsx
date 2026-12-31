import { Link } from '@tanstack/react-router'
import { memo, type ReactNode } from 'react'
import { FormattedMessage, useIntl } from 'react-intl'
import type { ProjectBody, TaskItem } from '../../api/gen/types'
import { Moment } from '../../ui/Moment'
import { PriorityMark } from '../../ui/Priority'
import { Assignee, Blocked, Due, ExtraMenu, extraName, ExtraShown, extraValue, FieldMenu, isFinished, valueOf, type Change, type Words } from '../tasks'
import { factsOf, type Column } from './columns'

const rowClass = 'absolute inset-x-0 top-0 grid items-center gap-x-2 border-be border-line px-3 hover:bg-hover'
const cellClass = 'flex h-full min-w-0 items-center rounded-control px-2'
const valueClass = `${cellClass} w-full gap-2 text-start [transition:background_var(--time-quick)] hover:bg-ink/7 data-[state=open]:bg-ink/7`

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
  isOpen: boolean
  isNarrow: boolean
  mayEdit: boolean
  isMarked: boolean
  onMark: (id: string, isOn: boolean, isRange: boolean) => void
  onChange: Change
}

// Remembered, because one of many changes while the others stay.
export const Row = memo(function Row({ task, columns, number, top, height, template, stop, isOpen, isNarrow, mayEdit, isMarked, onMark, ...rest }: Props) {
  const status = rest.project.statuses.find(s => s.id === task.status_id)
  const isDone = isFinished(status?.category)
  const { words } = rest
  const shown = (column: Column): ReactNode => {
    const { field } = factsOf(column)
    if (field) return valueOf(field, { task, project: rest.project, words }, true)
    if (column === 'key') return <span className="truncate text-muted tabular-nums font-stretch-92%">{task.key}</span>
    return (column === 'created_at' || column === 'updated_at') && <Moment at={task[column]} />
  }
  const cell = (column: Column) => {
    const at = { 'data-cell': column, tabIndex: stop === column ? 0 : -1 }
    if (column === 'mark')
      return (
        mayEdit && (
          <label className="flex h-full items-center justify-center">
            <input
              type="checkbox"
              className="m-0 size-[1.125rem]"
              aria-label={`${task.key} ${task.title}`}
              checked={isMarked}
              onChange={e => onMark(task.id, e.target.checked, (e.nativeEvent as MouseEvent).shiftKey)}
              {...at}
            />
          </label>
        )
      )
    const { field, extra } = factsOf(column, rest.project)
    if (extra) {
      const value = extraValue(task, extraName(extra.id)) === null ? <None /> : <ExtraShown field={extra} task={task} words={words} isLine />
      if (!mayEdit)
        return (
          <div className={cellClass} {...at}>
            {value}
          </div>
        )
      const button = (
        <button type="button" className={valueClass} {...at}>
          {value}
        </button>
      )
      return <ExtraMenu field={extra} task={task} workspace={rest.workspace} onChange={rest.onChange} trigger={button} />
    }
    if (column === 'title') return <Title {...{ task, isOpen, at }}>{isNarrow && <Second {...{ task, isDone, words }} status={status?.name} />}</Title>
    if (!field || !mayEdit)
      return (
        <div className={cellClass} {...at}>
          {shown(column) || <None />}
        </div>
      )
    const button = (
      <button type="button" className={valueClass} aria-haspopup="menu" {...at}>
        {shown(column) || <None />}
      </button>
    )
    return <FieldMenu field={field} task={task} trigger={button} {...rest} />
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
      data-open={task.key}
      {...at}
    >
      <span className="flex min-w-0 items-center gap-2">
        <span className="truncate font-[500] max-medium:text-[1rem]" title={task.title}>
          {task.title}
        </span>
        <Blocked task={task} />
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
      <span className="shrink-99 truncate tabular-nums font-stretch-92%">{task.key}</span>
      <span className="shrink-99 truncate">{status}</span>
      <span className="truncate empty:hidden">
        <Due day={task.due_date} isDone={isDone} />
      </span>
      <PriorityMark priority={task.priority} />
      <span className="ms-auto" title={formatMessage({ id: 'task.field.assignee_id' })}>
        <Assignee task={task} words={words} />
      </span>
    </span>
  )
}
