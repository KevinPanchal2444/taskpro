import { useRef, type FormEvent, type ReactNode } from 'react'
import { flushSync } from 'react-dom'
import { changeTask, labels, me, projectOf, projects, tasks, type Task } from '../../demo/tasks'
import { isCalm } from '../../ui/Glide'
import { Icon } from '../../ui/Icon'
import { ChoiceMenu, Menu, MenuItem, MenuLine } from '../../ui/Menu'
import { say } from '../../ui/messages'
import { Face, PriorityMark, SwatchLabel } from '../../ui/small'
import { Due, dueChoices, labelChoices, move, personChoices, priorityChoices, setField, Status, statusChoices, Tick } from './fields'
import { openMoveTask } from './MoveTask'

/** The task beside the page: the fields first, because they are what colleagues look up. */
export function TaskPanel({ task, onClose }: { task: Task; onClose: () => void }) {
  return (
    <>
      <TopBar task={task} onClose={onClose} />
      <div className="body">
        <h2>{task.title}</h2>
        <dl className="fields">
          <Fields task={task} />
          {task.text && (
            <>
              <div className="rule" />
              <dt>Description</dt>
              <dd className="read">{task.text}</dd>
            </>
          )}
          {task.subtasks.length > 0 && (
            <>
              <dt>Subtasks</dt>
              <dd className="said">
                <Subtasks task={task} />
              </dd>
            </>
          )}
          <div className="rule" />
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
    <div className="top">
      <button className="plain shut-narrow" onClick={onClose} aria-label="Back">
        <Icon name="caret-left" />
      </button>
      <span className="num">
        {projects[projectOf(task)]} / {task.key}
      </span>
      <button className="plain" onClick={copy} aria-label="Copy link">
        <Icon name="link-simple" />
      </button>
      <Menu
        name="More"
        align="end"
        trigger={
          <button className="plain more" aria-label="More">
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
      <button className="plain shut-wide" onClick={onClose} aria-label="Close">
        <Icon name="x" />
      </button>
    </div>
  )
}

function Fields({ task }: { task: Task }) {
  const field = (name: string, value: ReactNode, menu: (trigger: ReactNode) => ReactNode) => (
    <>
      <dt>{name}</dt>
      <dd>
        {menu(
          <button>
            <span className="hidden-text">{name}: </span>
            {value}
          </button>,
        )}
      </dd>
    </>
  )
  const none = (text: string) => <span className="muted">{text}</span>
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
  <span className="labels">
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
        <li key={s.name}>
          <Tick done={s.done} title={s.name} onPress={() => toggle(at)} />
          {s.name}
        </li>
      ))}
    </ul>
  )
}

const Comment = ({ time, who, text }: Task['comments'][number]) => (
  <>
    <dt className="num">{time}</dt>
    <dd className="said">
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
    const input = field.current!
    const text = input.value.trim()
    if (!text) return input.focus()
    const time = new Date().toLocaleTimeString('en-GB', { hour: '2-digit', minute: '2-digit' })
    flushSync(() => changeTask(task.key, { comments: [...task.comments, { time, who: me, text }] }))
    input.value = ''
    input
      .closest('.task')
      ?.querySelector('.body')
      ?.scrollTo({ top: 1e6, behavior: isCalm() ? 'auto' : 'smooth' })
  }
  return (
    <form className="write" onSubmit={send}>
      <input ref={field} aria-label="Comment" placeholder="Write a comment" autoComplete="off" />
      <button className="button">Comment</button>
    </form>
  )
}
