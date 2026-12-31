import { useQuery, useQueryClient, useSuspenseQuery } from '@tanstack/react-query'
import type { ReactElement } from 'react'
import { FormattedMessage } from 'react-intl'
import { ask } from '../../api/ask'
import { faceOf } from '../../api/files'
import type { TaskBody, WorkspaceBody } from '../../api/gen/types'
import { queries } from '../../api/queries'
import { Reason } from '../../api/Reason'
import { useChange } from '../../api/useChange'
import { Menu, MenuAction, MenuItem, MenuLine } from '../../ui/Menu'
import { complain, say } from '../../ui/messages'
import { Face } from '../../ui/small'

type Props = { workspace: WorkspaceBody; task: TaskBody; mayEdit: boolean; name: string; trigger: ReactElement; isOpenAtFirst?: boolean }

/** Begin or stop watching, and for whoever may change the task: let others hear of it too. They can stop by themselves. */
export function WatchMenu({ workspace: { id: workspace }, task, mayEdit, ...menu }: Props) {
  const client = useQueryClient()
  const me = useSuspenseQuery(queries.me).data.id
  const { data: people = [] } = useQuery({ ...queries.projectPeople(workspace, task.project_id), enabled: mayEdit })
  const isMine = task.watcher_ids.includes(me)
  const others = people.filter(p => p.id !== me && !task.watcher_ids.includes(p.id))
  const watch = useChange({
    mutationFn: ({ id, isOn }: { id: string; name?: string; isOn: boolean }) => {
      const path = { workspace_id: workspace, id: task.id }
      return isOn ? ask('PUT /workspaces/{workspace_id}/tasks/{id}/watchers/{user_id}', { path: { ...path, user_id: id } }) : ask('DELETE /workspaces/{workspace_id}/tasks/{id}/watchers/me', { path })
    },
    onSuccess: (_, { id, name, isOn }) => {
      client.setQueryData(queries.task(workspace, task.id).queryKey, old => old && { ...old, watcher_ids: [...old.watcher_ids.filter(w => w !== id), ...(isOn ? [id] : [])] })
      say(<FormattedMessage id={name ? 'watch.other' : isOn ? 'watch.on' : 'watch.off'} values={{ key: task.key, name }} />)
    },
    onError: fault => complain(<Reason fault={fault} changing />),
  })
  return (
    <Menu {...menu}>
      <MenuItem icon={isMine ? 'bell-slash' : 'bell'} onPick={() => watch.mutate({ id: me, isOn: !isMine })}>
        <FormattedMessage id={isMine ? 'watch.stop' : 'watch.start'} />
      </MenuItem>
      {others.length > 0 && (
        <>
          <MenuLine />
          <p className="px-2 py-1 text-small text-muted">
            <FormattedMessage id="watch.others" />
          </p>
        </>
      )}
      {others.map(p => (
        <MenuAction key={p.id} onPick={() => watch.mutate({ id: p.id, name: p.name, isOn: true })}>
          <Face name={p.name} picture={faceOf(workspace, p)} />
          <span className="min-w-0 wrap-anywhere">{p.name}</span>
        </MenuAction>
      ))}
    </Menu>
  )
}
