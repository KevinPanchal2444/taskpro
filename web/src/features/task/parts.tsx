import { useSuspenseQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { useCallback, type ReactNode } from 'react'
import { useIntl } from 'react-intl'
import { contentOf, previewOf } from '../../api/files'
import type { FileItem, ProjectBody, TaskBody, WorkspaceBody } from '../../api/gen/types'
import { queries } from '../../api/queries'
import { Picture } from '../../ui/Picture'
import type { Words } from '../tasks'
import { view } from './files/viewing'

/** The open task with everything around it. `isPage`: it has a page of its own and does not stand beside another one. */
export type Open = { workspace: WorkspaceBody; project: ProjectBody; task: TaskBody; words: Words; isPage: boolean }

/** The names and values of a task, in two columns. */
export const factsClass = 'grid grid-cols-[5.25rem_minmax(0,1fr)] gap-x-4'
export const nameClass = 'py-[0.375rem] font-[400] text-end text-muted max-medium:py-[0.6875rem]'

export const valueClass =
  '-ms-2 inline-flex min-h-control-list max-w-[calc(100%+var(--space-2))] min-w-0 items-center gap-2 rounded-control px-2 text-start [transition:background_var(--time-quick)] hover:bg-hover data-[state=open]:bg-hover max-medium:min-h-[2.75rem]'

/** Below the fields: what it is on the left, or above it on narrow screens. */
export function Part({ name, isPage, children }: { name: ReactNode; isPage: boolean; children: ReactNode }) {
  const Heading = isPage ? 'h2' : 'h3'
  return (
    <section className="mt-6 grid grid-cols-[5.25rem_minmax(0,1fr)] gap-x-4 max-medium:mt-4 max-medium:grid-cols-[minmax(0,1fr)]">
      <Heading className="py-[0.375rem] text-end text-interface font-[400] text-muted max-medium:text-start">{name}</Heading>
      <div className="min-w-0">{children}</div>
    </section>
  )
}

/** A link to another task: in the same place, beside the page or as a page. */
export function TaskLink({ workspace, isPage, to, className, children }: Pick<Open, 'workspace' | 'isPage'> & { to: string; className?: string; children: ReactNode }) {
  if (!isPage)
    return (
      <Link to="." search={old => ({ ...old, task: to })} className={className}>
        {children}
      </Link>
    )
  return (
    <Link to="/w/$slug/t/$key" params={{ slug: workspace.slug, key: to }} className={className}>
      {children}
    </Link>
  )
}

const largest = [480, 320] as const // pixels; the server makes them twice as wide as a column of text is on most screens

/** The size of a picture in a text, so that nothing jumps when it comes. */
function sizeOf({ width, height }: FileItem) {
  if (!width || !height) return {}
  const scale = Math.min(1, largest[0] / width, largest[1] / height)
  return { width: Math.round(width * scale), height: Math.round(height * scale) }
}

/** For the texts of a task: names of people, links for the keys of tasks in projects that one can see, and the files. */
export function useAround({ workspace, isPage, words, task: { id: task, files } }: Pick<Open, 'workspace' | 'isPage' | 'words' | 'task'>) {
  const { formatMessage } = useIntl()
  const { data: projects } = useSuspenseQuery(queries.projects(workspace.id))
  const nameOf = useCallback((person: string) => words.people.get(person)?.name, [words])
  const taskLink = useCallback(
    (key: string) =>
      projects.some(p => p.key === key.split('-')[0]) && (
        <TaskLink workspace={workspace} isPage={isPage} to={key}>
          {key}
        </TaskLink>
      ),
    [projects, workspace, isPage],
  )
  const picture = useCallback(
    (id: string, name: string) => {
      const file = files.find(f => f.id === id)
      return (
        <button type="button" data-picture="" aria-label={formatMessage({ id: 'file.open' }, { name })} onClick={() => view(task, { id, name })}>
          <Picture address={previewOf(workspace.id, id)} alt={name} {...(file && sizeOf(file))} />
        </button>
      )
    },
    [files, workspace, task, formatMessage],
  )
  const fileLink = useCallback(
    (id: string, text: ReactNode) => (
      <a href={contentOf(workspace.id, id)} download={files.find(f => f.id === id)?.name ?? ''}>
        {text}
      </a>
    ),
    [files, workspace],
  )
  return { nameOf, taskLink, picture, fileLink }
}
