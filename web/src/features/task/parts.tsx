import { useSuspenseQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { useCallback, type ReactNode } from 'react'
import type { ProjectBody, TaskBody, WorkspaceBody } from '../../api/gen/types'
import { queries } from '../../api/queries'
import type { Words } from '../tasks'

/** The open task with everything around it. `isPage`: it has a page of its own and does not stand beside another one. */
export type Open = { workspace: WorkspaceBody; project: ProjectBody; task: TaskBody; words: Words; isPage: boolean }

export const nameClass = 'py-[0.375rem] font-[400] text-end text-muted max-medium:py-[0.6875rem]'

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

/** For the texts of a task: the names of people, and links for the keys of tasks in projects that one can see. */
export function useAround({ workspace, isPage, words }: Pick<Open, 'workspace' | 'isPage' | 'words'>) {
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
  return { nameOf, taskLink }
}
