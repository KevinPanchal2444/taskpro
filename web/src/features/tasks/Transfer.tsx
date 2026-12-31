import '../../i18n/transfer'
import { useQuery, useQueryClient, useSuspenseQueries } from '@tanstack/react-query'
import { useState } from 'react'
import { FormattedMessage, useIntl } from 'react-intl'
import { ask } from '../../api/ask'
import { fieldOf, Form, useFields } from '../../api/Form'
import type { TaskItem, TransferPreviewBody } from '../../api/gen/types'
import { liveOf } from '../../api/live/live'
import { queries } from '../../api/queries'
import { Reason } from '../../api/Reason'
import { Dialog } from '../../ui/Dialog'
import { SelectField, Wrong } from '../../ui/fields'
import { say } from '../../ui/messages'

type Props = { workspace: string; tasks: TaskItem[]; open: boolean; onClose: () => void }
const mostAtOnce = 200
const mostNamed = 5

const inSteps = <T,>(all: T[]) => Array.from({ length: Math.ceil(all.length / mostAtOnce) }, (_, i) => all.slice(i * mostAtOnce, (i + 1) * mostAtOnce))
const once = <T,>(all: T[]) => [...new Set(all)]

/** To another project, with everything below them. First it says what changes there. */
export function Transfer({ workspace, tasks, open, onClose }: Props) {
  const title = <FormattedMessage id="transfer.title" values={{ count: tasks.length, key: tasks[0]?.key }} />
  return (
    <Dialog title={title} {...{ open, onClose }}>
      <Fields {...{ workspace, tasks, onClose }} />
    </Dialog>
  )
}

function Fields({ workspace, tasks: chosen, onClose }: Omit<Props, 'open'>) {
  const { formatMessage, formatList } = useIntl()
  const client = useQueryClient()
  const [tasks] = useState(chosen) // while they are on their way, they leave the page behind
  const froms = once(tasks.map(t => t.project_id))
  // All of it before the dialog is there: a part that loaded later would take the dialog away again until it has come.
  const [{ data: projects }, { data: fields }, { data: people }] = useSuspenseQueries({ queries: [queries.projects(workspace), queries.fields(workspace), queries.people(workspace)] })
  const bodies = useSuspenseQueries({ queries: froms.map(id => queries.project(workspace, id)) }).map(q => q.data)
  const places = projects.filter(p => /manager|contributor/.test(p.role) && !(froms.length === 1 && froms[0] === p.id))
  const form = useFields({ project: '' })
  const project = form.watch('project')
  /** For a status here the one that somebody has chosen there. */
  const [statuses, setStatuses] = useState<Record<string, string>>({})
  const { data: target } = useQuery({ ...queries.project(workspace, project), enabled: !!project })
  const preview = useQuery({
    queryKey: ['workspace', workspace, 'transfer', project, tasks.map(t => t.id)],
    enabled: !!project,
    gcTime: 0,
    queryFn: ({ signal }) =>
      Promise.all(
        inSteps(tasks.map(t => t.id)).map(task_ids => ask('POST /workspaces/{workspace_id}/tasks/transfer/preview', { signal, path: { workspace_id: workspace }, body: { project_id: project, task_ids } })),
      ),
  })
  const isKnown = !!preview.data && !!target
  const becomes = (from: string) => statuses[from] ?? preview.data!.flatMap(p => p.statuses).find(s => s.from === from)!.to

  const send = async () => {
    if (!isKnown) return void (await preview.refetch()) // nobody moves anything before having seen what changes
    const to = { project_id: project, statuses: once(preview.data!.flatMap(p => p.statuses).map(s => s.from)).map(from => ({ from, to: becomes(from) })) }
    const moved: TaskItem[] = []
    try {
      for (const some of inSteps(tasks)) {
        const { items } = await ask('POST /workspaces/{workspace_id}/tasks/bulk', { path: { workspace_id: workspace }, body: { tasks: some.map(({ id }) => ({ id })), transfer: to } })
        moved.push(...items)
      }
      onClose()
    } finally {
      liveOf(client, workspace).look()
      for (const { id } of moved) void client.invalidateQueries({ queryKey: ['workspace', workspace, 'task', id] })
      if (moved.length) say(<FormattedMessage id="transfer.done" values={{ count: moved.length, old: tasks.find(t => t.id === moved[0]!.id)!.key, key: moved[0]!.key, project: target!.name }} />)
    }
  }

  return (
    <Form form={form} onSend={send} onCancel={onClose} action={<FormattedMessage id="transfer.action" />}>
      <SelectField
        label={formatMessage({ id: 'transfer.project' })}
        help={places.length ? undefined : formatMessage({ id: 'transfer.nowhere' })}
        {...fieldOf(form, 'project', formatMessage({ id: 'transfer.project.needed' }))}
        onChange={e => {
          void form.register('project').onChange(e)
          form.clearErrors()
          setStatuses({})
        }}
      >
        <option value="">{formatMessage({ id: 'transfer.project.choose' })}</option>
        {places.map(p => (
          <option key={p.id} value={p.id}>
            {p.name}
          </option>
        ))}
      </SelectField>
      <div role="alert" className="*:px-0">
        {preview.error && (
          <Wrong>
            <Reason fault={preview.error} />
          </Wrong>
        )}
      </div>
      <div role="status" className="text-small text-muted">
        {!project || preview.error ? null : isKnown ? <Changes {...{ tasks, fields, people }} said={preview.data!} /> : <FormattedMessage id="transfer.looking" />}
      </div>
      {isKnown &&
        once(preview.data!.flatMap(p => p.statuses).map(s => s.from)).map(from => {
          const of = bodies.find(p => p.statuses.some(s => s.id === from))
          const name = of?.statuses.find(s => s.id === from)?.name
          return (
            <SelectField
              key={from}
              label={formatMessage({ id: 'transfer.status' }, { name: bodies.length > 1 ? formatList([name, of?.key].filter(Boolean) as string[], { type: 'unit' }) : name })}
              value={becomes(from)}
              onChange={e => setStatuses({ ...statuses, [from]: e.target.value })}
            >
              {target!.statuses.map(s => (
                <option key={s.id} value={s.id}>
                  {s.name}
                </option>
              ))}
            </SelectField>
          )
        })}
    </Form>
  )
}

type Known = { tasks: TaskItem[]; fields: { id: string; name: string }[]; people: { id: string; name: string }[]; said: TransferPreviewBody[] }
/** What is another thing in the other project, and who cannot follow. Nothing is said about what stays as it is. */
function Changes({ tasks, fields, people, said }: Known) {
  const { formatList, formatMessage } = useIntl()
  const count = said.reduce((sum, p) => sum + p.tasks, 0)
  const ids = new Set(tasks.map(t => t.id))
  const alone = tasks.filter(t => t.parent_id && !ids.has(t.parent_id)).length
  const hidden = once(said.flatMap(p => p.hidden_fields)).flatMap(id => fields.find(f => f.id === id)?.name ?? [])
  const concerned = new Map<string, boolean>()
  for (const { user_id, concerned: is } of said.flatMap(p => p.lose_access)) concerned.set(user_id, is || !!concerned.get(user_id))
  // First those who would miss the task.
  const lose = [...concerned].sort(([, a], [, b]) => Number(b) - Number(a)).flatMap(([id]) => people.find(p => p.id === id)?.name ?? [])
  const missing = [...concerned.values()].filter(Boolean).length
  const some = (names: string[], most: number) => formatList([...names.slice(0, most), ...(names.length > most ? [formatMessage({ id: 'transfer.others' }, { count: names.length - most })] : [])])
  return (
    <ul className="mt-2 mb-3 grid list-disc gap-1 ps-4" data-changes="">
      <li>
        <FormattedMessage id="transfer.tasks" values={{ count }} />
      </li>
      {alone > 0 && (
        <li>
          <FormattedMessage id="transfer.alone" values={{ count: alone }} />
        </li>
      )}
      {hidden.length > 0 && (
        <li>
          <FormattedMessage id="transfer.hidden" values={{ fields: formatList(hidden) }} />
        </li>
      )}
      {lose.length > 0 && (
        <li>
          <FormattedMessage id={missing ? 'transfer.lose.concerned' : 'transfer.lose'} values={{ names: some(lose, Math.max(missing, mostNamed)), count: missing, concerned: formatList(lose.slice(0, missing)) }} />
        </li>
      )}
    </ul>
  )
}
