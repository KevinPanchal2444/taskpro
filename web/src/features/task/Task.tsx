import '../../i18n/details'
import { useSuspenseQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { useRef, useState } from 'react'
import { FormattedMessage, useIntl } from 'react-intl'
import { Area } from '../../api/Area'
import type { TaskItem, WorkspaceBody } from '../../api/gen/types'
import { queries } from '../../api/queries'
import { useDialog } from '../../api/useDialog'
import { Button, IconButton, plainClass } from '../../ui/Button'
import { isComposing } from '../../ui/isComposing'
import { opens } from '../../ui/opens'
import { complain, say } from '../../ui/messages'
import { type Change, FieldMenu, loadTransfer, type MenuField, useChangeTask, useRestore, useTask, useWords, valueOf } from '../tasks'
import { whoChanged } from './history'
import { Description } from './Description'
import { Files } from './files/Files'
import { useTaskUploads } from './files/Uploads'
import { useIncoming } from './files/useIncoming'
import { factsClass, nameClass, Part, TaskLink, valueClass, type Open } from './parts'
import { Extras } from './Extras'
import { Links } from './Links'
import { Stream } from './Stream'
import { Subtasks } from './Subtasks'
import { Watchers } from './Watchers'
import { NewComment } from './NewComment'

/** A task, the same beside a page and as a page: first what colleagues look up, then the text, then what was said. */
export function Task({ workspace, id, isPage }: { workspace: WorkspaceBody; id: string; isPage: boolean }) {
  const task = useTask(workspace.id, id)
  const { data: project } = useSuspenseQuery(queries.project(workspace.id, task.project_id))
  const words = useWords(workspace.id, task.project_id)
  const change = useChangeTask(workspace.id, project, words)
  const open: Open = { workspace, project, task, words, isPage }
  const may = (permission: string) => !task.deleted_at && project.permissions.includes(permission)
  const mayAttach = may('files.write')
  const uploading = useTaskUploads(open)
  const { isOver, places } = useIncoming(mayAttach ? uploading.add : undefined)
  return (
    <div data-task={task.id} className={`relative flex min-h-0 flex-1 flex-col low:overflow-auto ${isPage ? 'mx-auto w-full max-w-[52rem]' : ''}`} {...places}>
      {isOver && (
        <div className="pointer-events-none absolute inset-0 z-2 grid place-items-center bg-marker/34 inset-ring-2 inset-ring-marker" data-drop="">
          <p className="rounded-float bg-float px-4 py-3 shadow-float">
            <FormattedMessage id="file.drop" values={{ key: task.key }} />
          </p>
        </div>
      )}
      <Top {...open} mayDelete={may('tasks.delete')} mayMove={may('tasks.edit')} />
      <div className="min-h-0 flex-1 overflow-auto px-6 pb-6 low:flex-none low:overflow-visible max-medium:px-4">
        {task.deleted_at && (
          <Area failed="" loading={null}>
            <Deleted {...open} />
          </Area>
        )}
        <Title {...open} mayEdit={may('tasks.edit')} onChange={change} />
        <Fields {...open} mayEdit={may('tasks.edit')} onChange={change} />
        <Description {...open} mayEdit={may('tasks.edit')} mayAttach={mayAttach} />
        <Subtasks {...open} mayEdit={may('tasks.edit')} mayCreate={may('tasks.create')} onChange={change} />
        <Links {...open} mayEdit={may('tasks.edit')} />
        <Files {...open} {...{ mayAttach, uploading }} mayModerate={may('comments.moderate')} />
        <Part isPage={isPage} name={<FormattedMessage id="stream.name" />}>
          <Area failed={<FormattedMessage id="stream.failed" />}>
            <Stream {...open} mayWrite={may('comments.write')} mayModerate={may('comments.moderate')} mayAttach={mayAttach} />
          </Area>
        </Part>
      </div>
      {may('comments.write') && <NewComment {...open} mayAttach={mayAttach} />}
    </div>
  )
}

const topButtonClass = `${plainClass} max-medium:size-[3rem] max-medium:*:text-[1.375rem]`

const TaskMenu = opens(() => import('./TaskMenu').then(m => m.TaskMenu))

/** Where the task belongs, and what one can do with it. The place that shows the task draws the button that closes it. */
function Top({ workspace, project, task, isPage, mayDelete, mayMove }: Open & { mayDelete: boolean; mayMove: boolean }) {
  const { formatMessage } = useIntl()
  const transfer = useDialog(loadTransfer)
  const [isMoving, setMoving] = useState(false)
  const onTransfer = () => {
    void transfer.load()
    setMoving(true)
  }
  const address = `/w/${workspace.slug}/t/${task.key}`
  const copy = () =>
    navigator.clipboard.writeText(location.origin + address).then(
      () => say(<FormattedMessage id="task.link.copied" />),
      () => complain(<FormattedMessage id="task.link.refused" values={{ address: location.origin + address }} />),
    )
  return (
    <div className="flex items-center gap-[2px] ps-6 pe-[3.25rem] pt-3 pb-2 max-medium:ps-[3.5rem] max-medium:pe-1 max-medium:pt-1 data-[page]:pe-4 data-[page]:max-medium:ps-4 not-data-page:low:sticky not-data-page:low:top-0 not-data-page:low:z-1 not-data-page:low:bg-sheet" data-page={isPage || undefined}>
      <nav className="me-auto min-w-0 truncate text-muted tabular-nums font-stretch-92%" aria-label={formatMessage({ id: 'task.path' })}>
        <Link to="/w/$slug/p/$key" params={{ slug: workspace.slug, key: project.key }} className="text-inherit no-underline hover:underline">
          {project.name}
        </Link>
        {' / '}
        {task.parent_id && (
          <Area failed="" loading={null}>
            <Parent {...{ workspace, isPage }} id={task.parent_id} />
          </Area>
        )}
        {task.key}
      </nav>
      <IconButton className={topButtonClass} icon="link-simple" name={formatMessage({ id: 'task.link.copy' })} onClick={copy} />
      {(mayDelete || mayMove || !isPage) && (
        <TaskMenu
          {...{ workspace, task, isPage, mayDelete }}
          onTransfer={mayMove ? onTransfer : undefined}
          trigger={<IconButton className={topButtonClass} icon="dots-three" name={formatMessage({ id: 'task.more' })} />}
        />
      )}
      {transfer.show({ workspace: workspace.id, tasks: [task], open: isMoving, onClose: () => setMoving(false) })}
    </div>
  )
}

function Parent({ workspace, isPage, id }: Pick<Open, 'workspace' | 'isPage'> & { id: string }) {
  const { key, title } = useTask(workspace.id, id)
  return (
    <>
      <TaskLink {...{ workspace, isPage }} to={key} className="text-inherit no-underline hover:underline">
        <span title={title}>{key}</span>
      </TaskLink>
      {' / '}
    </>
  )
}

/** The task went to the bin while it was open, or a link led to it there. */
function Deleted({ workspace, project, task, words }: Open) {
  const { data: history } = useSuspenseQuery(queries.history(workspace.id, task.id))
  const restore = useRestore(workspace.id, task.id)
  const who = words.people.get(history.findLast(e => e.kind === 'task.deleted')?.actor_id ?? '')?.name
  return (
    <div role="status" className="mb-4 flex flex-wrap items-center gap-3 rounded-card bg-marker/34 px-3 py-2">
      <FormattedMessage id="task.is_deleted" values={{ who: who ?? <FormattedMessage id="history.somebody" /> }} />
      {project.permissions.includes('tasks.delete') && (
        <Button working={restore.isPending} onClick={() => restore.mutate()}>
          <FormattedMessage id="task.restore" />
        </Button>
      )}
    </div>
  )
}

const titleClass = 'min-w-0 rounded-control text-start wrap-anywhere text-heading font-[620] tracking-[-0.014em]'

/** A press on the title makes a field of it. Enter or leaving saves, Esc leaves it as it was. */
function Title({ task, isPage, mayEdit, workspace, words, onChange }: Open & { mayEdit: boolean; onChange: Change }) {
  const { formatMessage } = useIntl()
  /** The task as it was when the writing began, so that the server notices what others did since. */
  const [base, setBase] = useState<TaskItem>()
  const button = useRef<HTMLButtonElement>(null)
  const isLeft = useRef(false)
  const Heading = isPage ? 'h1' : 'h2'
  const end = (value?: string) => {
    if (isLeft.current) return
    isLeft.current = true
    const title = value?.replace(/\s+/g, ' ').trim()
    if (title && title !== base!.title) void onChange({ ...task, title: base!.title, version: base!.version }, 'title', title)
    setBase(undefined)
    requestAnimationFrame(() => document.activeElement === document.body && button.current?.focus())
  }
  if (!base)
    return (
      <Heading className="-mx-2 text-heading">
        {mayEdit ? (
          <button
            ref={button}
            type="button"
            className={`${titleClass} w-full cursor-text px-2 py-1 hover:bg-hover`}
            title={formatMessage({ id: 'task.title.edit' })}
            onClick={() => {
              isLeft.current = false
              setBase(task)
            }}
          >
            {task.title}
          </button>
        ) : (
          <span className={`${titleClass} block px-2 py-1`}>{task.title}</span>
        )}
      </Heading>
    )
  return (
    <>
      <Heading className="sr-only">{task.title}</Heading>
      <textarea
        ref={field => field?.focus()}
        className={`${titleClass} -mx-2 block w-[calc(100%+var(--space-2)*2)] [field-sizing:content] resize-none border-0 bg-sheet px-2 py-1 inset-ring inset-ring-line-strong`}
        aria-label={formatMessage({ id: 'task.field.title' })}
        defaultValue={task.title}
        maxLength={500}
        rows={2}
        onKeyDown={e => {
          if ((e.key !== 'Enter' && e.key !== 'Escape') || isComposing(e)) return
          e.preventDefault()
          end(e.key === 'Enter' ? e.currentTarget.value : undefined)
        }}
        onBlur={e => end(e.target.value)}
      />
      {task.title !== base.title && (
        <p role="status" className="text-small text-muted">
          <Area failed="" loading={null}>
            <Changed {...{ workspace, task, words }} />
          </Area>
        </p>
      )}
    </>
  )
}

/** While somebody is writing a title: who has changed it meanwhile. What is typed stays. */
function Changed({ workspace, task, words }: Pick<Open, 'workspace' | 'task' | 'words'>) {
  const { data } = useSuspenseQuery(queries.history(workspace.id, task.id))
  const who = words.people.get(whoChanged(data, 'title')?.actor_id ?? '')?.name
  return <FormattedMessage id="task.title.changed" values={{ who: who ?? <FormattedMessage id="history.somebody" />, value: task.title }} />
}

const fields: MenuField[] = ['status_id', 'assignee_id', 'due_date', 'priority', 'label_ids', 'start_date', 'type_id']

/** Empty ones show only for those who may fill them. */
function Fields({ workspace, project, task, words, mayEdit, onChange }: Open & { mayEdit: boolean; onChange: Change }) {
  return (
    <>
      <dl className={`mt-3 ${factsClass}`}>
        {fields.map(field => {
          const value = valueOf(field, { task, project, words })
          if (!value && !mayEdit) return null
          const name = <FormattedMessage id={`task.short.${field as 'status_id'}`} />
          return (
            <div key={field} className={`col-span-2 grid grid-cols-subgrid ${value ? '' : 'print:hidden'}`}>
              <dt className={nameClass}>{name}</dt>
              <dd className="m-0 flex min-h-control-list min-w-0 items-center gap-2 max-medium:min-h-[2.75rem]">
                {mayEdit ? (
                  <FieldMenu
                    {...{ field, project, words, task, onChange }}
                    workspace={workspace.id}
                    trigger={
                      <button type="button" className={valueClass} data-field={field}>
                        <span className="sr-only">{name}: </span>
                        {value || (
                          <span className="text-muted">
                            <FormattedMessage id={`task.add.${field as 'due_date'}`} />
                          </span>
                        )}
                      </button>
                    }
                  />
                ) : (
                  value
                )}
              </dd>
            </div>
          )
        })}
      </dl>
      <Extras {...{ workspace, project, task, words, mayEdit, onChange }} />
      <Watchers {...{ workspace, project, task, words, mayEdit }} />
    </>
  )
}
