import { Link } from '@tanstack/react-router'
import { useRef, useState, type ReactElement, type ReactNode } from 'react'
import { FormattedMessage, useIntl } from 'react-intl'
import type { ProjectBody, TaskItem, WorkspaceBody } from '../../api/gen/types'
import { useDialog } from '../../api/useDialog'
import { Icon } from '../../ui/Icon'
import { PriorityMark } from '../../ui/Priority'
import { StatusBox } from '../../ui/StatusBox'
import { useNarrow } from '../navigation'
import { Blocked, Due, FieldMenu, isFinished, loadFieldMenu, statusAfterBox, statusOf, useChangeTask, type Words } from '../tasks'

type Props = {
  workspace: WorkspaceBody
  project: ProjectBody
  words: Words
  task: TaskItem
  isOpen: boolean
  /** Its day does not stand in the margin. */
  isDated: boolean
  onFinished: (task: TaskItem, isDone: boolean) => void
}

// Below the title where the page is narrow, with or without a task beside it.
const rowClass =
  'flex min-h-[2.25rem] items-center gap-2 rounded-control ps-2 hover:bg-hover aria-[current]:bg-selected max-medium:flex-wrap max-medium:items-start max-medium:gap-x-3 max-medium:gap-y-0 max-medium:rounded-none max-medium:px-4 max-medium:py-1 @max-page-medium/page:flex-wrap @max-page-medium/page:gap-y-0 @max-page-medium/page:py-1'
const factsClass = 'flex min-w-0 items-center gap-2 max-medium:basis-full max-medium:flex-wrap max-medium:gap-y-0 max-medium:ps-[1.625rem] @max-page-medium/page:basis-full @max-page-medium/page:ps-[1.625rem]'
const anyWidthClass = 'max-medium:w-auto @max-page-medium/page:w-auto'
const cellClass = 'flex min-h-control-list min-w-0 shrink-0 items-center gap-1 rounded-control px-2 text-start max-medium:-mx-2 max-medium:min-h-[2.25rem] max-medium:max-w-[calc(100%+0.5rem)] max-medium:shrink max-medium:gap-2'

export function Row({ workspace, project, words, task, isOpen, isDated, onFinished }: Props) {
  const { formatMessage } = useIntl()
  const change = useChangeTask(workspace.id, project, words)
  const status = statusOf(project, task.status_id)
  const isDone = isFinished(status.category)
  const mayEdit = project.permissions.includes('tasks.edit')
  const isDayFirst = useNarrow() && isDated // the others have only a symbol there

  const set: typeof change = async (of, field, value) => {
    const isDone = isFinished(statusOf(project, field === 'status_id' ? value : of.status_id).category)
    onFinished({ ...of, [field]: value }, isDone)
    const now = await change(of, field, value)
    if (now && isDone) onFinished(now, true)
    return now
  }
  const finish = () => {
    const next = statusAfterBox(project, isDone)
    if (next) void set(task, 'status_id', next.id)
  }
  const menu = { workspace: workspace.id, project, words, task, onChange: set }
  const box = <StatusBox category={status.category} colour={status.color} />
  const day = isDated ? <Due day={task.due_date} isDone={isDone} /> : mayEdit && <Icon name="calendar-blank" className="text-[1.125rem] text-muted" />
  const dayCell = (
    <Cell key="day" name="day" label={<FormattedMessage id="task.field.due_date" />} widthClass="w-[10rem]" menu={mayEdit && (trigger => <FieldMenu field="due_date" {...menu} trigger={trigger} />)}>
      {day}
    </Cell>
  )
  return (
    <li className={rowClass} data-task-row={task.key} data-id={task.id} aria-current={isOpen || undefined}>
      {mayEdit ? (
        <Box name={formatMessage({ id: 'subtasks.finish' }, { title: task.title })} title={status.name} isDone={isDone} onFinish={finish} menu={menu}>
          {box}
        </Box>
      ) : (
        <span title={status.name}>{box}</span>
      )}
      <Link
        to="."
        search={old => ({ ...old, task: task.key })}
        data-open={task.key}
        className={`min-w-0 flex-1 py-1 text-inherit no-underline hover:underline max-medium:wrap-anywhere medium:truncate ${isDone ? 'text-muted line-through' : ''}`}
        title={task.title}
      >
        {task.title}
      </Link>
      <span className={factsClass}>
        {isDayFirst && dayCell}
        <Blocked task={task} />
        <span className={`w-[8rem] truncate text-muted ${anyWidthClass}`} title={project.name}>
          {project.name}
        </span>
        <span className={`w-[5.5rem] shrink-0 ${anyWidthClass}`}>
          <PriorityMark priority={task.priority} />
        </span>
        <Cell name="status" label={<FormattedMessage id="task.field.status_id" />} widthClass="w-[8rem]" menu={mayEdit && (trigger => <FieldMenu field="status_id" {...menu} trigger={trigger} />)}>
          <span className="truncate">{status.name}</span>
        </Cell>
        {!isDayFirst && dayCell}
      </span>
    </li>
  )
}

type CellProps = { name: string; label: ReactNode; widthClass: string; menu: false | ((trigger: ReactElement) => ReactElement); children: ReactNode }

/** A value that can be changed where it stands, if one may. `name` finds the button again when the row has moved. */
function Cell({ name, label, widthClass, menu, children }: CellProps) {
  const className = `${cellClass} ${widthClass} ${anyWidthClass}`
  if (!menu) return <span className={className}>{children}</span>
  return menu(
    <button type="button" className={`${className} [transition:background_var(--time-quick)] hover:bg-ink/7 data-[state=open]:bg-ink/7`} data-in-row={name}>
      <span className="sr-only">{label}</span>
      {children}
    </button>,
  )
}

type BoxProps = { name: string; title: string; isDone: boolean; onFinish: () => void; menu: Omit<Parameters<typeof FieldMenu>[0], 'field' | 'trigger'>; children: ReactNode }
const longPress = 500

/** A press finishes the task or opens it again. The other statuses come with a right click, a long press, or Shift and Enter. */
function Box({ name, title, isDone, onFinish, menu, children }: BoxProps) {
  const [isAsked, setAsked] = useState(false)
  const others = useDialog(loadFieldMenu)
  const held = useRef<{ timer?: ReturnType<typeof setTimeout>; isLong?: boolean }>({})
  const ask = () => {
    setAsked(true)
    void others.load()
  }
  const letGo = () => clearTimeout(held.current.timer)
  return (
    <span className="relative -m-1 flex max-medium:-m-3 max-medium:mt-[-0.4375rem]">
      <button
        type="button"
        role="checkbox"
        aria-checked={isDone}
        aria-label={name}
        title={title}
        aria-keyshortcuts="Shift+Enter"
        data-in-row="box"
        className="group/tick touch-manipulation rounded-control p-1 select-none [-webkit-touch-callout:none] max-medium:p-3"
        onClick={() => !held.current.isLong && onFinish()}
        onContextMenu={e => {
          e.preventDefault()
          ask()
        }}
        onKeyDown={e => {
          held.current = {}
          if (e.key !== 'Enter' || !e.shiftKey) return
          e.preventDefault()
          ask()
        }}
        // Not every phone makes a right click of a long press.
        onPointerDown={e => {
          letGo()
          held.current = {}
          if (e.pointerType === 'touch')
            held.current.timer = setTimeout(() => {
              held.current.isLong = true
              ask()
            }, longPress)
        }}
        onPointerUp={letGo}
        onPointerLeave={letGo}
        onPointerCancel={letGo}
      >
        {children}
      </button>
      {isAsked &&
        others.show({
          ...menu,
          field: 'status_id',
          trigger: <span className="pointer-events-none absolute inset-0" />,
          isOpenAtFirst: true,
          onClosed: () => {
            setAsked(false)
            document.querySelector<HTMLElement>(`[data-task-row="${menu.task.key}"] [data-in-row=box]`)?.focus()
          },
        })}
    </span>
  )
}
