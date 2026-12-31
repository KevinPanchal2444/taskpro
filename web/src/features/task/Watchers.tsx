import { useQuery, useQueryClient } from '@tanstack/react-query'
import { useEffect } from 'react'
import { FormattedMessage, useIntl } from 'react-intl'
import { ask } from '../../api/ask'
import { liveOf } from '../../api/live/live'
import { queries } from '../../api/queries'
import { opens } from '../../ui/opens'
import { Face } from '../../ui/small'
import { factsClass, nameClass, valueClass, type Open } from './parts'

const WatchMenu = opens(() => import('./WatchMenu').then(m => m.WatchMenu))
const mostFaces = 6

/** Who hears of changes. Everybody who sees the task may watch it, also without the right to change it. */
export function Watchers({ workspace, project, task, words, mayEdit }: Omit<Open, 'isPage'> & { mayEdit: boolean }) {
  const { formatMessage } = useIntl()
  useReadHere(workspace.id, task.id)
  const people = task.watcher_ids.flatMap(id => words.people.get(id) ?? [])
  const name = <FormattedMessage id="watch.name" />
  const faces = (
    <>
      {people.slice(0, mostFaces).map(p => (
        <Face key={p.id} name={p.name} label={p.name} picture={p.picture} />
      ))}
      {people.length > mostFaces && <span className="text-muted">+{people.length - mostFaces}</span>}
      {!people.length && (
        <span className="text-muted">
          <FormattedMessage id="watch.nobody" />
        </span>
      )}
    </>
  )
  return (
    <dl className={factsClass}>
      <dt className={nameClass}>{name}</dt>
      <dd className="m-0 flex min-h-control-list min-w-0 items-center gap-1 max-medium:min-h-[2.75rem]" data-watchers={people.length}>
        {task.deleted_at || project.archived_at ? (
          faces
        ) : (
          <WatchMenu
            {...{ workspace, task, mayEdit }}
            name={formatMessage({ id: 'watch.of' }, { key: task.key })}
            trigger={
              <button type="button" className={`${valueClass} gap-1`} data-field="watchers">
                <span className="sr-only">{name}: </span>
                {faces}
              </button>
            }
          />
        )}
      </dd>
    </dl>
  )
}

/** Whoever has a task open has read what the inbox says about it, also what comes meanwhile, but not in a tab behind others. */
function useReadHere(workspace: string, task: string) {
  const client = useQueryClient()
  const { data } = useQuery(queries.unread(workspace))
  useEffect(() => {
    if (!data?.unread) return
    const read = () => {
      if (document.hidden) return
      // If that fails, it stays unread. The next news or the next look asks again.
      ask('POST /workspaces/{workspace_id}/notifications/read', { path: { workspace_id: workspace }, body: { task_id: task } }).then(
        ({ at }) => at && liveOf(client, workspace).look(),
        () => undefined,
      )
    }
    read()
    document.addEventListener('visibilitychange', read)
    return () => document.removeEventListener('visibilitychange', read)
  }, [client, workspace, task, data])
}
