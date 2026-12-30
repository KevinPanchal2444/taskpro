import { useSuspenseQueries, useSuspenseQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { FormattedMessage } from 'react-intl'
import type { ProjectBody, SearchHit, WorkspaceBody } from '../../api/gen/types'
import { queries, type Sought } from '../../api/queries'
import { Button } from '../../ui/Button'
import { MarginPart } from '../../ui/small'
import { StatusBox } from '../../ui/StatusBox'
import { statusOf } from '../tasks'
import { Marked } from './Marked'

const most = 50

/** The hits in the order of the server. Neighbours of one project share its name in the margin. */
export function Hits({ workspace, sought, onEverywhere }: { workspace: WorkspaceBody; sought: Sought; onEverywhere: () => void }) {
  const { items, only_newest } = useSuspenseQuery(queries.search(workspace.id, sought)).data
  const ids = [...new Set(items.map(t => t.project_id))]
  const projects = new Map(useSuspenseQueries({ queries: ids.map(id => queries.project(workspace.id, id)) }).map(({ data }) => [data.id, data]))
  const isFiltered = !!(sought.project ?? sought.status ?? sought.person)
  const parts: SearchHit[][] = []
  for (const hit of items) {
    if (parts.at(-1)?.[0]!.project_id === hit.project_id) parts.at(-1)!.push(hit)
    else parts.push([hit])
  }
  return (
    <>
      <MarginPart margin={null} as="div">
        <div className="grid justify-items-start gap-3 px-2 max-medium:px-4">
          <p role="status" className={`wrap-anywhere ${items.length ? 'text-muted' : ''}`}>
            {!items.length ? (
              <FormattedMessage id={isFiltered ? 'search.nothing_filtered' : 'search.nothing'} values={{ words: sought.q }} />
            ) : (
              <FormattedMessage id={only_newest ? 'search.newest' : items.length === most ? 'search.first' : 'search.count'} values={{ count: items.length }} />
            )}
          </p>
          {!items.length && isFiltered && (
            <Button onClick={onEverywhere}>
              <FormattedMessage id="search.everywhere" />
            </Button>
          )}
        </div>
      </MarginPart>
      {parts.map(hits => {
        const project = projects.get(hits[0]!.project_id)!
        return (
          <MarginPart key={hits[0]!.id} margin={<h2 className="text-interface font-[600] wrap-anywhere">{project.name}</h2>}>
            {hits.map(hit => (
              <Hit key={hit.id} slug={workspace.slug} project={project} hit={hit} />
            ))}
          </MarginPart>
        )
      })}
    </>
  )
}

function Hit({ slug, project, hit }: { slug: string; project: ProjectBody; hit: SearchHit }) {
  const status = statusOf(project, hit.status_id)
  return (
    <li className="grid max-w-[48rem] grid-cols-[1.125rem_minmax(0,1fr)] gap-x-2 rounded-control px-2 py-2 hover:bg-hover max-medium:rounded-none max-medium:px-4" data-hit={hit.key}>
      <StatusBox category={status.category} colour={status.color} />
      <div className="grid min-w-0 gap-1">
        <Link to="/w/$slug/t/$key" params={{ slug, key: hit.key }} className="wrap-anywhere text-inherit no-underline hover:underline">
          <Marked text={hit.title} marks={hit.title_marks} />
        </Link>
        <p className="text-small wrap-anywhere text-muted">
          {hit.key} · {status.name}
        </p>
        {hit.passage && (
          <p className="line-clamp-3 text-small wrap-anywhere" data-passage>
            <Marked text={hit.passage} marks={hit.passage_marks} />
          </p>
        )}
      </div>
    </li>
  )
}
