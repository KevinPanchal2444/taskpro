import { useQueryClient } from '@tanstack/react-query'
import { useRef, useState, type FormEvent } from 'react'
import { FormattedMessage, useIntl } from 'react-intl'
import { ask } from '../../api/ask'
import type { TaskItem } from '../../api/gen/types'
import { liveOf } from '../../api/live/live'
import { Reason } from '../../api/Reason'
import { useChange } from '../../api/useChange'
import { Button } from '../../ui/Button'
import { controlClass } from '../../ui/fields'
import { announce, complain } from '../../ui/messages'
import { StatusBox } from '../../ui/StatusBox'
import { Assignee, isFinished, itemOf, type Change } from '../tasks'
import { Part, TaskLink, type Open } from './parts'

type Props = Open & { mayEdit: boolean; mayCreate: boolean; onChange: Change }

/** The parts of a task. The box finishes one, or opens it again. */
export function Subtasks({ mayEdit, mayCreate, onChange, ...open }: Props) {
  const { project, task, words } = open
  const { formatMessage } = useIntl()
  const [isAdding, setAdding] = useState(false)
  const all = task.subtasks
  if (!all.length && !mayCreate) return null
  const statusOf = (t: TaskItem) => project.statuses.find(s => s.id === t.status_id)!
  const done = all.filter(t => isFinished(statusOf(t).category)).length
  const toggle = (t: TaskItem) => {
    const next = project.statuses.find(s => s.category === (isFinished(statusOf(t).category) ? 'todo' : 'done'))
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
              const { category, color, name } = statusOf(t)
              const isDone = isFinished(category)
              const box = <StatusBox category={category} colour={color} />
              return (
                <li key={t.id} className="flex min-h-[2rem] items-center gap-2 max-medium:min-h-[2.75rem]">
                  {mayEdit ? (
                    <button
                      type="button"
                      role="checkbox"
                      aria-checked={isDone}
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
                  <TaskLink workspace={open.workspace} isPage={open.isPage} to={t.key} className={`min-w-0 flex-1 truncate text-inherit no-underline hover:underline ${isDone ? 'text-muted' : ''}`}>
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
function Add({ workspace, task, onClose }: Open & { onClose: () => void }) {
  const { formatMessage } = useIntl()
  const client = useQueryClient()
  const [title, setTitle] = useState('')
  const box = useRef<HTMLFormElement>(null)
  const add = useChange({
    mutationFn: (title: string) => ask('POST /workspaces/{workspace_id}/tasks', { path: { workspace_id: workspace.id }, body: { project_id: task.project_id, parent_id: task.id, title } }),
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
          if (e.key !== 'Escape') return
          e.preventDefault()
          close()
        }}
        onBlur={() => !title && onClose()}
      />
    </form>
  )
}
