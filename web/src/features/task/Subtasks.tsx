import { useQueryClient } from '@tanstack/react-query'
import { useRef, useState, type FormEvent } from 'react'
import { FormattedMessage, useIntl } from 'react-intl'
import { ask } from '../../api/ask'
import type { TaskItem } from '../../api/gen/types'
import { liveOf } from '../../api/live/live'
import { Reason } from '../../api/Reason'
import { useChange } from '../../api/useChange'
import { useKeys } from '../../api/useKeys'
import { Button } from '../../ui/Button'
import { controlClass } from '../../ui/fields'
import { isComposing } from '../../ui/isComposing'
import { announce, complain } from '../../ui/messages'
import { StatusBox } from '../../ui/StatusBox'
import { openNewTask } from '../commands'
import { Assignee, isFinished, itemOf, neededOf, statusAfterBox, statusOf, type Change } from '../tasks'
import { Part, TaskLink, type Open } from './parts'

type Props = Open & { mayEdit: boolean; mayCreate: boolean; onChange: Change }

/** The parts of a task. The box finishes one, or opens it again. */
export function Subtasks({ mayEdit, mayCreate, onChange, ...open }: Props) {
  const { project, task, words } = open
  const { formatMessage } = useIntl()
  const [isAdding, setAdding] = useState(false)
  const all = task.subtasks
  if (!all.length && !mayCreate) return null
  const isDone = (t: TaskItem) => isFinished(statusOf(project, t.status_id).category)
  const done = all.filter(isDone).length
  const toggle = (t: TaskItem) => {
    const next = statusAfterBox(project, isDone(t))
    if (next) void onChange(t, 'status_id', next.id)
  }
  return (
    <Part isPage={open.isPage} name={<FormattedMessage id="subtasks.name" />}>
      {all.length > 0 && (
        <>
          <p className="py-[0.375rem] text-muted">
            <FormattedMessage id="subtasks.done" values={{ done, count: all.length }} />
          </p>
          <ul>
            {all.map(t => {
              const { category, color, name } = statusOf(project, t.status_id)
              const box = <StatusBox category={category} colour={color} />
              return (
                <li key={t.id} className="flex min-h-[2rem] items-center gap-2 max-medium:min-h-[2.75rem]">
                  {mayEdit ? (
                    <button
                      type="button"
                      role="checkbox"
                      aria-checked={isDone(t)}
                      aria-label={formatMessage({ id: 'subtasks.finish' }, { title: t.title })}
                      title={name}
                      className="-m-1 rounded-control p-1 hover:bg-hover"
                      onClick={() => toggle(t)}
                    >
                      {box}
                    </button>
                  ) : (
                    <span title={name}>{box}</span>
                  )}
                  <TaskLink workspace={open.workspace} isPage={open.isPage} to={t.key} className={`min-w-0 flex-1 truncate text-inherit no-underline hover:underline ${isDone(t) ? 'text-muted' : ''}`}>
                    {t.title}
                  </TaskLink>
                  <Assignee task={t} words={words} />
                </li>
              )
            })}
          </ul>
        </>
      )}
      {mayCreate &&
        (isAdding ? (
          <Add {...open} onClose={() => setAdding(false)} />
        ) : (
          <Button onClick={() => setAdding(true)} data-add-subtask="">
            <FormattedMessage id="subtasks.add" />
          </Button>
        ))}
    </Part>
  )
}

/** Stays open, so that five subtasks take five lines. */
function Add({ workspace, project, task, onClose }: Open & { onClose: () => void }) {
  const { formatMessage } = useIntl()
  const client = useQueryClient()
  const [title, setTitle] = useState('')
  const withKey = useKeys()
  const box = useRef<HTMLFormElement>(null)
  const add = useChange({
    scope: { id: `new in ${task.id}` }, // one after another, or the server orders them as they happen to arrive
    mutationFn: (title: string) => {
      const body = { project_id: task.project_id, parent_id: task.id, title }
      return withKey(body, idempotencyKey => ask('POST /workspaces/{workspace_id}/tasks', { path: { workspace_id: workspace.id }, body, idempotencyKey }))
    },
    onSuccess: now => {
      liveOf(client, workspace.id).show(itemOf(now), [], now.seq)
      announce(formatMessage({ id: 'task.created' }, { key: now.key }))
      void client.invalidateQueries({ queryKey: ['workspace', workspace.id, 'task', task.id] })
    },
    onError: (fault, title) => {
      setTitle(now => now || title)
      complain(<FormattedMessage id="task.not_created" values={{ title, reason: <Reason fault={fault} changing /> }} />)
    },
  })
  const send = (e: FormEvent) => {
    e.preventDefault()
    if (!title.trim()) return
    if (neededOf(project).length) {
      onClose() // one line has no room for the extra fields that this project asks for
      return openNewTask({ project: project.id, parent: { id: task.id, key: task.key }, title: title.trim() })
    }
    add.mutate(title.trim())
    setTitle('')
  }
  const close = () => {
    const place = box.current?.parentElement
    onClose()
    requestAnimationFrame(() => document.activeElement === document.body && place?.querySelector<HTMLElement>('[data-add-subtask]')?.focus())
  }
  return (
    <form ref={box} onSubmit={send}>
      <input
        ref={field => field?.focus()}
        className={`${controlClass} w-full`}
        aria-label={formatMessage({ id: 'subtasks.title' })}
        placeholder={formatMessage({ id: 'task.new.placeholder' })}
        autoComplete="off"
        value={title}
        onChange={e => setTitle(e.target.value)}
        onKeyDown={e => {
          if (e.key !== 'Escape' || isComposing(e)) return
          e.preventDefault()
          close()
        }}
        onBlur={() => !title && onClose()}
      />
    </form>
  )
}
