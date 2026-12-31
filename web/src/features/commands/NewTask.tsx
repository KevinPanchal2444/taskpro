import '../../i18n/projects'
import '../../i18n/work'
import { useQueryClient, useSuspenseQuery } from '@tanstack/react-query'
import { useNavigate } from '@tanstack/react-router'
import { startTransition, useEffect, useState, type ComponentProps, type ReactNode } from 'react'
import { FormattedMessage, useIntl } from 'react-intl'
import { Area } from '../../api/Area'
import { ask } from '../../api/ask'
import { fieldOf, Form, useFields } from '../../api/Form'
import type { ProjectItem, TaskItem, WorkspaceBody } from '../../api/gen/types'
import { liveOf } from '../../api/live/live'
import { queries } from '../../api/queries'
import { useChange } from '../../api/useChange'
import { useKeys } from '../../api/useKeys'
import { buttonLooks } from '../../ui/Button'
import { Dialog } from '../../ui/Dialog'
import { TextArea, TextField, TickBox, Wrong } from '../../ui/fields'
import { ChoiceMenu } from '../../ui/Menu'
import { say } from '../../ui/messages'
import { ExtraMenu, extraName, ExtraShown, FieldMenu, isExtra, itemOf, neededOf, useWords, valueOf, withExtra, type Change, type MenuField } from '../tasks'
import { lastProject, rememberProject } from './lastProject'
import { begun, type Begun } from './opened'

/** What is chosen with a menu. A status belongs to its project, so it is gone when that changes. */
type Facts = Pick<TaskItem, 'priority' | 'assignee_id' | 'due_date' | 'label_ids' | 'custom'> & { project?: string; status_id?: string; parent?: Begun['parent'] }
const nothing: Facts = { priority: 0, assignee_id: null, due_date: null, label_ids: [], custom: {} }

type Props = { workspace: WorkspaceBody; /** Key of the project that is open. */ projectKey?: string; open: boolean; onClose: () => void }

/** Only the title has to be typed. What was typed stays when the dialog is closed without creating the task. */
export function NewTask({ workspace, projectKey, open, onClose }: Props) {
  const { data } = useSuspenseQuery(queries.projects(workspace.id))
  const [facts, setFacts] = useState(nothing)
  const [isMore, setMore] = useState(false)
  const form = useFields({ title: '', description: '' })
  const from = begun.use()
  const [taken, setTaken] = useState<Begun>()
  if (from && from !== taken) {
    setTaken(from)
    setFacts({ ...nothing, project: from.project, status_id: from.status_id, parent: from.parent })
  }
  useEffect(() => {
    if (!from) return
    form.setValue('title', from.title)
    begun.set(() => undefined) // or it would come back in another workspace
  }, [from, form])
  const projects = data.filter(p => p.role === 'manager' || p.role === 'contributor').toSorted((a, b) => a.name.localeCompare(b.name))
  const last = open ? lastProject(workspace.id) : null
  const project = projects.find(p => p.id === facts.project) ?? projects.find(p => p.key === projectKey) ?? projects.find(p => p.id === last) ?? projects[0]
  return (
    <Dialog title={<FormattedMessage id="task.new" />} open={open} onClose={onClose} returnTo={() => document.querySelector('main')} wide>
      <div className="px-2">
        {project ? (
          <Area failed={<FormattedMessage id="project.failed" />}>
            <Fields {...{ workspace, project, projects, facts, setFacts, isMore, setMore, form, onClose }} />
          </Area>
        ) : (
          <p className="py-4">
            <FormattedMessage id="task.new.no_project" />
          </p>
        )}
      </div>
    </Dialog>
  )
}

type FieldsProps = {
  workspace: WorkspaceBody
  project: ProjectItem
  projects: ProjectItem[]
  facts: Facts
  setFacts: (change: (old: Facts) => Facts) => void
  isMore: boolean
  setMore: (isMore: boolean) => void
  form: ReturnType<typeof useFields<{ title: string; description: string }>>
  onClose: () => void
}
const chosenLater: MenuField[] = ['status_id', 'assignee_id', 'priority', 'due_date', 'label_ids']

function Fields({ workspace: { id: workspace, slug }, project: { id }, projects, facts, setFacts, isMore, setMore, form, onClose }: FieldsProps) {
  const { formatMessage, formatList } = useIntl()
  const client = useQueryClient()
  const navigate = useNavigate()
  const { data: project } = useSuspenseQuery(queries.project(workspace, id))
  const words = useWords(workspace)
  // The menus of a task work with one that is not there yet, too.
  const task = { id: '', key: formatMessage({ id: 'task.new' }), project_id: id, ...facts, status_id: project.statuses.find(s => s.id === facts.status_id)?.id ?? project.statuses[0]!.id } as TaskItem
  const set: Change = (_, field, value) => {
    setFacts(old => ({ ...old, project: id, ...(isExtra(field) ? { custom: withExtra(old, field, value) } : { [field]: value }) }))
    return Promise.resolve(undefined)
  }
  const needed = neededOf(project)
  const [missing, setMissing] = useState<string[]>([])
  const withKey = useKeys()
  const create = useChange({
    mutationFn: ({ title, description }: { title: string; description: string }) => {
      const { status_id, priority, assignee_id, due_date, label_ids } = task
      const body = { project_id: id, title, status_id, priority, assignee_id, due_date, ...(description.trim() && { description }), ...(label_ids.length && { labels_add: label_ids }), ...(facts.parent && { parent_id: facts.parent.id }), ...(needed.length && { custom: Object.fromEntries(needed.map(f => [f.id, facts.custom[f.id]])) }) }
      return withKey(body, idempotencyKey => ask('POST /workspaces/{workspace_id}/tasks', { path: { workspace_id: workspace }, body, idempotencyKey }))
    },
    onSuccess: (now, sent) => {
      const live = liveOf(client, workspace)
      live.show(itemOf(now), [], now.seq)
      live.look()
      rememberProject(workspace, id)
      const show = () => void navigate({ to: '/w/$slug/t/$key', params: { slug, key: now.key } })
      say(<FormattedMessage id="task.created" values={{ key: now.key }} />, { name: <FormattedMessage id="task.created.open" />, run: show })
      // Somebody closed the dialog meanwhile, opened it again and is writing the next one.
      const { title, description } = form.getValues()
      if (title !== sent.title || description !== sent.description) return
      form.reset()
      setFacts(({ assignee_id, label_ids }) => (isMore ? { ...nothing, project: id, assignee_id, label_ids } : nothing))
      if (isMore) requestAnimationFrame(() => form.setFocus('title')) // the form knows its fields again after it is drawn
      else onClose()
    },
  })
  const send = (values: { title: string; description: string }) => {
    const empty = needed.filter(f => facts.custom[f.id] === undefined).map(f => f.name)
    setMissing(empty)
    return empty.length ? Promise.resolve() : create.mutateAsync(values)
  }
  return (
    // eslint-disable-next-line jsx-a11y/no-static-element-interactions -- the keys come from the fields inside
    <div
      onKeyDown={e => {
        if (e.key !== 'Enter' || !(e.ctrlKey || e.metaKey) || e.defaultPrevented) return
        e.preventDefault()
        e.currentTarget.querySelector('form')?.requestSubmit()
      }}
    >
      <Form form={form} onSend={send} onCancel={onClose} action={<FormattedMessage id="task.create" />}>
        {/* eslint-disable-next-line jsx-a11y/no-autofocus -- somebody asked for exactly this field */}
        <TextField autoFocus label={formatMessage({ id: 'task.field.title' })} autoComplete="off" {...fieldOf(form, 'title', formatMessage({ id: 'task.title.missing' }))} />
        {facts.parent && (
          <p className="text-muted">
            <FormattedMessage id="task.new.below" values={{ key: facts.parent.key }} />
          </p>
        )}
        <div className="flex flex-wrap gap-2 pt-2">
          <ChoiceMenu
            name={formatMessage({ id: 'field.project' })}
            choices={projects.map(p => ({ value: p.id, text: <span className="min-w-0 wrap-anywhere">{p.name}</span>, typed: p.name }))}
            chosen={id}
            onPick={project => startTransition(() => (setMissing([]), setFacts(old => ({ ...old, project, status_id: undefined, parent: undefined, custom: {} }))))} // the fields stay until it is loaded
            trigger={<Chip field="project" label={<FormattedMessage id="field.project" />} shown={<span className="truncate">{project.name}</span>} />}
          />
          {chosenLater.map(field => (
            <FieldMenu
              key={field}
              {...{ field, task, project, words, workspace }}
              onChange={set}
              trigger={<Chip field={field} label={<FormattedMessage id={`task.field.${field}`} />} shown={valueOf(field, { task, project, words }, true)} />}
            />
          ))}
          {needed.map(f => (
            <ExtraMenu
              key={f.id}
              {...{ task, workspace }}
              field={f}
              onChange={set}
              trigger={<Chip field={extraName(f.id)} label={f.name} shown={facts.custom[f.id] !== undefined && <ExtraShown {...{ task, words }} field={f} />} />}
            />
          ))}
        </div>
        <div role="alert" className="*:px-0 *:pt-2 *:pb-0">
          {missing.length > 0 && (
            <Wrong>
              <FormattedMessage id="task.new.needed" values={{ fields: formatList(missing) }} />
            </Wrong>
          )}
        </div>
        <TextArea label={formatMessage({ id: 'task.field.description' })} {...fieldOf(form, 'description')} />
        <TickBox label={<FormattedMessage id="task.new.more" />} checked={isMore} onChange={e => setMore(e.target.checked)} />
      </Form>
    </div>
  )
}

/** A field as one button: its name while it is empty, then its value. The menu gives it what else a button needs. */
function Chip({ field, label, shown, ...rest }: { field: string; label: ReactNode; shown: ReactNode } & ComponentProps<'button'>) {
  return (
    <button type="button" data-chip={field} className={`${buttonLooks.normal} min-w-0 max-medium:min-h-[2.5rem]`} {...rest}>
      <span className={shown ? 'sr-only' : 'text-muted'}>{label}</span>
      {shown}
    </button>
  )
}
