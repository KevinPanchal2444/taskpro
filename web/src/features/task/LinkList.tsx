import '../../i18n/links'
import { useQueryClient, useSuspenseQueries } from '@tanstack/react-query'
import { useId } from 'react'
import { FormattedMessage, useIntl } from 'react-intl'
import { ask } from '../../api/ask'
import type { LinkItem } from '../../api/gen/types'
import { liveOf } from '../../api/live/live'
import { queries } from '../../api/queries'
import { Reason } from '../../api/Reason'
import { useChange } from '../../api/useChange'
import { IconButton } from '../../ui/Button'
import { complain, say } from '../../ui/messages'
import { StatusBox } from '../../ui/StatusBox'
import { keepFocus } from '../../ui/useKeptFocus'
import { isFinished, statusOf } from '../tasks'
import { TaskLink, type Open } from './parts'
import { useLink } from './useLink'

const kinds = ['blocked_by', 'blocks', 'relates', 'duplicates', 'duplicated_by'] as const

/** The linked tasks by what they have to do with this one: first those it waits for. */
export function LinkList({ mayEdit, ...open }: Open & { mayEdit: boolean }) {
  const { workspace, task, isPage } = open
  const { formatMessage } = useIntl()
  const id = useId()
  const client = useQueryClient()
  const ids = [...new Set(task.links.map(l => l.task.project_id))]
  const projects = new Map(useSuspenseQueries({ queries: ids.map(p => queries.project(workspace.id, p)) }).map(({ data }) => [data.id, data]))
  const onError = (fault: Error) => complain(<Reason fault={fault} changing />)
  const link = useLink(workspace.id, task.id)
  const remove = useChange({
    mutationFn: (l: LinkItem) => ask('DELETE /workspaces/{workspace_id}/links/{id}', { path: { workspace_id: workspace.id, id: l.id } }),
    onSuccess: (_, { id, kind, task: { id: other, key } }) => {
      client.setQueryData(queries.task(workspace.id, task.id).queryKey, old => old && { ...old, links: old.links.filter(l => l.id !== id) })
      liveOf(client, workspace.id).look()
      keepFocus('[data-add-link]')
      say(<FormattedMessage id="links.removed" values={{ key }} />, { name: <FormattedMessage id="action.undo" />, run: () => link.mutate({ kind, other }, { onError }) })
    },
    onError,
  })
  return kinds.map(kind => {
    const links = task.links.filter(l => l.kind === kind)
    if (!links.length) return null
    return (
      <div key={kind} className="mb-2">
        <p id={`${id}-${kind}`} className="py-[0.375rem] text-muted">
          <FormattedMessage id={`links.${kind}`} />
        </p>
        <ul aria-labelledby={`${id}-${kind}`}>
          {links.map(l => {
            const { key, title, project_id, status_id } = l.task
            const { category, color, name } = statusOf(projects.get(project_id)!, status_id)
            return (
              <li key={l.id} className="flex min-h-[2rem] items-center gap-2 max-medium:min-h-[2.75rem]" data-link={key}>
                <span title={name}>
                  <StatusBox category={category} colour={color} />
                  <span className="sr-only">{name}</span>
                </span>
                <TaskLink workspace={workspace} isPage={isPage} to={key} className={`flex min-w-0 flex-1 gap-2 text-inherit no-underline hover:underline ${isFinished(category) ? 'text-muted' : ''}`}>
                  <span className="shrink-0 text-muted tabular-nums font-stretch-92%">{key}</span>
                  <span className="truncate" title={title}>
                    {title}
                  </span>
                </TaskLink>
                {mayEdit && <IconButton icon="x" name={formatMessage({ id: 'links.remove' }, { key })} disabled={remove.isPending} onClick={() => remove.mutate(l)} />}
              </li>
            )
          })}
        </ul>
      </div>
    )
  })
}
