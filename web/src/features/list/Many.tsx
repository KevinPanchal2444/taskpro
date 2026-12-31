import '../../i18n/many'
import '../../i18n/transfer'
import { useQueryClient } from '@tanstack/react-query'
import { useEffect, useRef, useState } from 'react'
import { FormattedMessage, useIntl } from 'react-intl'
import type { ProjectBody, TaskItem } from '../../api/gen/types'
import type { Asked } from '../../api/live/lists'
import { liveOf } from '../../api/live/live'
import { queries } from '../../api/queries'
import { Reason } from '../../api/Reason'
import { useDialog } from '../../api/useDialog'
import { Button } from '../../ui/Button'
import { complain } from '../../ui/messages'
import { FieldMenu, labelsChanged, loadTransfer, type Change, type Words } from '../tasks'
import { useMany, type ManyField } from './useMany'

const most = 1000
const fields: ManyField[] = ['status_id', 'assignee_id', 'priority', 'label_ids', 'due_date']
const ofProject: ManyField[] = ['status_id', 'assignee_id']

type Props = {
  workspace: string
  /** Those that are chosen. */
  tasks: TaskItem[]
  /** Of these tasks. */
  projects: ProjectBody[]
  words: Words
  asked: Asked
  total: number
  onChoose: (ids: string[]) => void
  onEnd: () => void
}

/** How many tasks are chosen, and what one can do with all of them. */
export function Many({ workspace, tasks, projects, words, asked, total, onChoose, onEnd }: Props) {
  const { formatMessage } = useIntl()
  const client = useQueryClient()
  const { progress, change, remove } = useMany(workspace)
  const [isLoading, setLoading] = useState(false)
  const transfer = useDialog(loadTransfer)
  const [isMoving, setMoving] = useState(false)
  const count = tasks.length
  const end = useRef<HTMLButtonElement>(null)
  // The chosen tasks have left the list, and the button that was pressed can do nothing any more. A menu gives the focus
  // back with a timer, so this comes after it.
  useEffect(() => {
    if (count) return
    const timer = setTimeout(() => {
      const { activeElement: at } = document
      if (at === document.body || at?.matches(':disabled')) end.current?.focus()
    }, 100)
    return () => clearTimeout(timer)
  }, [count])

  /** The list has loaded only what one has seen. */
  const chooseAll = async () => {
    setLoading(true)
    const list = () => client.getQueryData(queries.tasks(workspace, asked).queryKey)?.sections[0]
    try {
      while (list()?.next && list()!.items.length < most) await liveOf(client, workspace).more(asked)
      onChoose((list()?.items ?? []).slice(0, most).map(t => t.id))
    } catch (fault) {
      complain(<Reason fault={fault} />)
    }
    setLoading(false)
  }

  // The menus are made for one task. This one has what all of them have in common, and nothing where they differ.
  const same = <T,>(of: (task: TaskItem) => T, otherwise: T) => (tasks.every(t => of(t) === of(tasks[0]!)) ? of(tasks[0]!) : otherwise)
  const common: TaskItem | undefined = tasks[0] && {
    ...tasks[0],
    key: formatMessage({ id: 'many.tasks' }, { count }),
    status_id: same(t => t.status_id, ''),
    assignee_id: same(t => t.assignee_id, ''),
    priority: same(t => t.priority, -1),
    due_date: same(t => t.due_date, ''),
    label_ids: tasks[0].label_ids.filter(l => tasks.every(t => t.label_ids.includes(l))),
  }
  const onChange: Change = async (_, field, value) => {
    if (!progress) await change(tasks, field as ManyField, field === 'label_ids' ? labelsChanged(common!.label_ids, value as string[]) : { [field]: value })
    return undefined
  }
  return (
    <div role="group" aria-label={formatMessage({ id: 'many.name' })} className="flex flex-wrap items-center gap-2 px-2 pb-2 max-medium:px-4 print:hidden" data-many>
      <span role="status" className="me-2 font-[600]">
        {progress && progress.count > 200 ? <FormattedMessage id="many.progress" values={progress} /> : <FormattedMessage id="many.count" values={{ count }} />}
      </span>
      <Button working={isLoading} onClick={() => void chooseAll()}>
        <FormattedMessage id={total > most ? 'many.first' : 'many.all'} values={{ count: Math.min(total, most) }} />
      </Button>
      {fields.map(field => {
        const isPossible = common && (projects.length === 1 || !ofProject.includes(field))
        const button = (
          <Button disabled={!isPossible}>
            <FormattedMessage id={`task.field.${field}`} />
          </Button>
        )
        return <span key={field}>{isPossible ? <FieldMenu {...{ field, workspace, words, onChange }} project={projects[0]!} task={common} trigger={button} /> : button}</span>
      })}
      {projects.every(p => p.permissions.includes('tasks.edit')) && (
        <Button
          disabled={!count}
          working={transfer.isLoading}
          onClick={() => {
            void transfer.load()
            setMoving(true)
          }}
        >
          <FormattedMessage id="transfer.open" />
        </Button>
      )}
      {transfer.show({ workspace, tasks, open: isMoving, onClose: () => setMoving(false) })}
      {projects.every(p => p.permissions.includes('tasks.delete')) && (
        <Button icon="trash" disabled={!count} working={!!progress} onClick={() => void remove(tasks)}>
          <FormattedMessage id="many.delete" />
        </Button>
      )}
      <Button ref={end} onClick={onEnd}>
        <FormattedMessage id="many.end" />
      </Button>
      {projects.length > 1 && (
        <p className="w-full text-small text-muted">
          <FormattedMessage id="many.mixed" />
        </p>
      )}
    </div>
  )
}
