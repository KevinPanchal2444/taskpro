import { useRef, type FormEvent, type ReactNode } from 'react'
import { flushSync } from 'react-dom'
import { changeTask, labels, me, projectOf, projects, tasks, type Task } from '../../demo/tasks'
import { buttonLooks, plainClass } from '../../ui/Button'
import { isCalm } from '../../ui/Glide'
import { Icon } from '../../ui/Icon'
import { ChoiceMenu, Menu, MenuItem, MenuLine } from '../../ui/Menu'
import { say } from '../../ui/messages'
import { Face, PriorityMark, SwatchLabel } from '../../ui/small'
import { Due, dueChoices, labelChoices, move, personChoices, priorityChoices, setField, Status, statusChoices, Tick } from './fields'
import { openMoveTask } from './MoveTask'

const nameClass = 'py-[0.375rem] text-end text-muted max-medium:py-[0.6875rem]'
const saidClass = 'm-0 block min-h-control-list py-[0.375rem] max-medium:min-h-[2.75rem] max-medium:py-[0.625rem]'
const topButtonClass = `${plainClass} max-medium:size-[3rem] max-medium:*:text-[1.375rem]`

/** The task beside the page: the fields first, because they are what colleagues look up. */
export function TaskPanel({ task, onClose }: { task: Task; onClose: () => void }) {
  return (
    <>
      <TopBar task={task} onClose={onClose} />
      <div className="flex-1 overflow-auto px-6 pb-6 max-medium:px-4">
        <h2>{task.title}</h2>
        <dl className="my-4 grid grid-cols-[5.25rem_minmax(0,1fr)] gap-x-4 gap-y-0">
          <Fields task={task} />
          {task.text && (
            <>
              <div className="col-[1/-1] h-6" />
              <dt className={nameClass}>Description</dt>
              <dd className="m-0 block min-h-control-list py-[0.25rem] text-reading text-pretty max-medium:min-h-[2.75rem] max-medium:py-[0.625rem]">
                {task.text}
              </dd>
            </>
          )}
          {task.subtasks.length > 0 && (
            <>
              <dt className={nameClass}>Subtasks</dt>
              <dd className={saidClass}>
                <Subtasks task={task} />
              </dd>
            </>
          )}
          <div className="col-[1/-1] h-6" />
          {task.comments.map((c, at) => (
            <Comment key={at} {...c} />
          ))}
        </dl>
      </div>
      <WriteComment task={task} />
    </>
  )
}

function TopBar({ task, onClose }: { task: Task; onClose: () => void }) {
  const copy = () =>
    navigator.clipboard.writeText(location.href).then(
      () => say('Link copied'),
      () => say('The browser did not allow copying. The address of this page is the link'),
    )
  const remove = () => {
    const old = tasks.get()
    onClose()
    tasks.set(all => all.filter(t => t.key !== task.key))
    say(`${task.key} is in the bin for 30 days`, { name: 'Undo', run: () => tasks.set(() => old) })
  }
  return (
    <div className="flex items-center gap-[2px] ps-6 pe-3 pt-3 pb-2 max-medium:p-1">
      <button className={`${topButtonClass} medium:hidden`} data-close onClick={onClose} aria-label="Back">
        <Icon name="caret-left" />
      </button>
      <span className="me-auto text-muted tabular-nums font-stretch-92%">
        {projects[projectOf(task)]} / {task.key}
      </span>
      <button className={topButtonClass} onClick={copy} aria-label="Copy link">
        <Icon name="link-simple" />
      </button>
      <Menu
        name="More"
        align="end"
        trigger={
          <button className={topButtonClass} data-more aria-label="More">
            <Icon name="dots-three" />
          </button>
        }
      >
        <MenuItem icon="arrows-out-cardinal" onPick={() => openMoveTask(task.key)}>
          Move to…
        </MenuItem>
        {task.assignee !== me && (
          <MenuItem icon="user" onPick={() => setField(task, 'assignee', me)}>
            Give it to me
          </MenuItem>
        )}
        <MenuLine />
        <MenuItem icon="trash" danger onPick={remove}>
          Delete task
        </MenuItem>
      </Menu>
      <button className={`${topButtonClass} max-medium:hidden`} data-close onClick={onClose} aria-label="Close">
        <Icon name="x" />
      </button>
    </div>
  )
}

function Fields({ task }: { task: Task }) {
  const field = (name: string, value: ReactNode, menu: (trigger: ReactNode) => ReactNode) => (
    <>
      <dt className={nameClass}>{name}</dt>
      <dd className="m-0 flex min-h-control-list items-center gap-2 max-medium:min-h-[2.75rem]">
        {menu(
          <button className="-ms-2 inline-flex min-h-control-list max-w-[calc(100%+var(--space-2))] items-center gap-2 rounded-control px-2 [transition:background_var(--time-quick)] hover:bg-hover max-medium:min-h-[2.75rem]">
            <span className="sr-only">{name}: </span>
            {value}
          </button>,
        )}
      </dd>
    </>
  )
  const none = (text: string) => <span className="text-muted">{text}</span>
  return (
    <>
      {field('Status', <Status id={task.status} />, trigger => (
        <ChoiceMenu name="Status" trigger={trigger} choices={statusChoices} chosen={task.status} onPick={status => move(task.key, status)} />
      ))}
      {field(
        'Assignee',
        <>
          <Face name={task.assignee} />
          {task.assignee}
        </>,
        trigger => (
          <ChoiceMenu name="Assignee" trigger={trigger} choices={personChoices} chosen={task.assignee} onPick={name => setField(task, 'assignee', name)} />
        ),
      )}
      {field('Due', task.due ? <Due task={task} /> : none('Add a date'), trigger => (
        <ChoiceMenu name="Due" trigger={trigger} choices={dueChoices()} chosen={task.due} onPick={due => setField(task, 'due', due)} />
      ))}
      {field('Priority', task.priority ? <PriorityMark priority={task.priority} /> : none('None'), trigger => (
        <ChoiceMenu
          name="Priority"
          trigger={trigger}
          choices={priorityChoices}
          chosen={task.priority}
          onPick={priority => setField(task, 'priority', priority)}
        />
      ))}
      {field('Labels', task.labels.length ? <Labels names={task.labels} /> : none('Add a label'), trigger => (
        <ChoiceMenu
          name="Labels"
          trigger={trigger}
          choices={labelChoices}
          chosen={task.labels[0] ?? null}
          onPick={label => setField(task, 'labels', label ? [label] : [])}
        />
      ))}
    </>
  )
}

export const Labels = ({ names }: { names: string[] }) => (
  <span className="flex flex-wrap gap-x-[0.75rem] gap-y-[0.125rem]">
    {names.map(name => (
      <SwatchLabel key={name} name={name} colour={labels[name]!} />
    ))}
  </span>
)

function Subtasks({ task }: { task: Task }) {
  const toggle = (at: number) => changeTask(task.key, { subtasks: task.subtasks.map((s, i) => (i === at ? { ...s, done: !s.done } : s)) })
  return (
    <ul>
      {task.subtasks.map((s, at) => (
        <li key={s.name} className="ms-[-0.4375rem] flex min-h-[2rem] items-center gap-1">
          <Tick done={s.done} title={s.name} onPress={() => toggle(at)} />
          {s.name}
        </li>
      ))}
    </ul>
  )
}

const Comment = ({ time, who, text }: Task['comments'][number]) => (
  <>
    <dt className={`${nameClass} tabular-nums font-stretch-92%`}>{time}</dt>
    <dd className={saidClass}>
      <strong>{who}</strong>
      <br />
      {text}
    </dd>
  </>
)

function WriteComment({ task }: { task: Task }) {
  const field = useRef<HTMLInputElement>(null)
  const send = (e: FormEvent) => {
    e.preventDefault()
    const form = e.currentTarget
    const input = field.current!
    const text = input.value.trim()
    if (!text) return input.focus()
    const time = new Date().toLocaleTimeString('en-GB', { hour: '2-digit', minute: '2-digit' })
    flushSync(() => changeTask(task.key, { comments: [...task.comments, { time, who: me, text }] }))
    input.value = ''
    form.previousElementSibling?.scrollTo({ top: 1e6, behavior: isCalm() ? 'auto' : 'smooth' })
  }
  return (
    <form className="flex gap-2 p-3 *:[button]:min-h-control-form *:[button]:rounded-card max-medium:*:[button]:min-h-[3rem]" onSubmit={send}>
      <input
        ref={field}
        className="min-h-control-form min-w-0 flex-1 rounded-card border-0 bg-sheet px-3 inset-ring inset-ring-line-strong max-medium:min-h-[3rem]"
        aria-label="Comment"
        placeholder="Write a comment"
        autoComplete="off"
      />
      <button className={buttonLooks.normal}>Comment</button>
    </form>
  )
}
