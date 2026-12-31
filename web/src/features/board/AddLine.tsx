import { useQueryClient } from '@tanstack/react-query'
import { useEffect, useRef, useState, type FormEvent } from 'react'
import { FormattedMessage, useIntl } from 'react-intl'
import { ask } from '../../api/ask'
import type { ProjectBody, StatusItem } from '../../api/gen/types'
import { liveOf } from '../../api/live/live'
import { Reason } from '../../api/Reason'
import { useChange } from '../../api/useChange'
import { useKeys } from '../../api/useKeys'
import { controlClass } from '../../ui/fields'
import { isComposing } from '../../ui/isComposing'
import { announce, complain } from '../../ui/messages'
import { openNewTask } from '../commands'
import { itemOf, neededOf } from '../tasks'

/** A line for the title of a new task. It stays open, so that five tasks take five lines. */
export function AddLine({ workspace, project, status, onClose }: { workspace: string; project: ProjectBody; status: StatusItem; onClose: () => void }) {
  const { formatMessage } = useIntl()
  const client = useQueryClient()
  const field = useRef<HTMLInputElement>(null)
  const [title, setTitle] = useState('')
  const withKey = useKeys()
  useEffect(() => {
    field.current?.scrollIntoView({ block: 'nearest' })
    field.current?.focus()
  }, [])
  const add = useChange({
    scope: { id: `new in ${status.id}` }, // one after another, or the server orders them as they happen to arrive
    mutationFn: (title: string) => {
      const body = { project_id: project.id, status_id: status.id, title }
      return withKey(body, idempotencyKey => ask('POST /workspaces/{workspace_id}/tasks', { path: { workspace_id: workspace }, body, idempotencyKey }))
    },
    onSuccess: task => {
      liveOf(client, workspace).show(itemOf(task), [], task.seq)
      announce(formatMessage({ id: 'task.created' }, { key: task.key }))
      requestAnimationFrame(() => field.current?.scrollIntoView({ block: 'nearest' }))
    },
    onError: (fault, title) => {
      setTitle(now => now || title) // unless the next one is being typed already
      complain(<FormattedMessage id="task.not_created" values={{ title, reason: <Reason fault={fault} changing /> }} />)
    },
  })
  const send = (e: FormEvent) => {
    e.preventDefault()
    if (!title.trim()) return
    if (neededOf(project).length) {
      onClose() // one line has no room for the extra fields that this project asks for
      return openNewTask({ project: project.id, status_id: status.id, title: title.trim() })
    }
    add.mutate(title.trim())
    setTitle('')
  }
  return (
    <form onSubmit={send} className="p-[2px]">
      <input
        ref={field}
        className={`${controlClass} w-full`}
        aria-label={formatMessage({ id: 'task.new.title' }, { status: status.name })}
        placeholder={formatMessage({ id: 'task.new.placeholder' })}
        autoComplete="off"
        value={title}
        onChange={e => setTitle(e.target.value)}
        onKeyDown={e => {
          if (e.key !== 'Escape' || isComposing(e)) return
          e.preventDefault()
          onClose()
        }}
        onBlur={() => !title && onClose()}
      />
    </form>
  )
}
