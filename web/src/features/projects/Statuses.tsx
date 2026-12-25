import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { FormattedMessage, useIntl } from 'react-intl'
import { ask } from '../../api/ask'
import type { ProjectBody, StatusItem, WorkspaceBody } from '../../api/gen/types'
import { queries } from '../../api/queries'
import { useDialog } from '../../api/useDialog'
import { Glide } from '../../ui/Glide'
import { Icon } from '../../ui/Icon'
import { Menu, MenuItem, MenuLine } from '../../ui/Menu'
import { say } from '../../ui/messages'
import { MarginPart } from '../../ui/small'
import { StatusBox } from '../../ui/StatusBox'
import { keepFocus } from '../../ui/useKeptFocus'
import { HeadButton } from '../navigation'
import { nameClass, noteClass, rowButtonClass, rowClass, wordsClass } from './looks'
import { SettingsHead } from './SettingsHead'

const mostStatuses = 30

/** The statuses of a project in the order in which they stand on the board. */
export function Statuses({ workspace, project }: { workspace: WorkspaceBody; project: ProjectBody }) {
  const { formatMessage } = useIntl()
  const client = useQueryClient()
  const { id, statuses } = project
  const [open, setOpen] = useState<{ what?: 'edit' | 'delete'; status?: StatusItem }>({})
  const edit = useDialog(() => import('./StatusDialog').then(m => m.StatusDialog))
  const remove = useDialog(() => import('./DeleteStatus').then(m => m.DeleteStatus))
  const begin = (what: 'edit' | 'delete', status?: StatusItem) => {
    setOpen({ what, status })
    void (what === 'edit' ? edit : remove).load()
  }
  const onClose = () => setOpen(old => ({ ...old, what: undefined })) // The status stays while the dialog fades away.
  const order = useMutation({
    mutationFn: ({ ids }: { ids: string[]; moved: StatusItem }) =>
      ask('PUT /workspaces/{workspace_id}/projects/{id}/statuses/order', { path: { workspace_id: workspace.id, id }, body: { ids } }),
    onSuccess: async (_, { ids, moved }) => {
      await client.invalidateQueries({ queryKey: queries.project(workspace.id, id).queryKey })
      keepFocus(`[data-status="${moved.id}"]`)
      say(<FormattedMessage id="status.moved" values={{ name: moved.name, place: ids.indexOf(moved.id) + 1, count: ids.length }} />)
    },
  })
  const move = (at: number, by: 1 | -1) => {
    const ids = statuses.map(s => s.id)
    order.mutate({ ids: ids.toSpliced(at, 1).toSpliced(at + by, 0, ids[at]!), moved: statuses[at]! })
  }
  return (
    <>
      <SettingsHead workspace={workspace} project={project} page="statuses">
        {statuses.length < mostStatuses && (
          <HeadButton icon="plus" working={edit.isLoading && !open.status} onClick={() => begin('edit')}>
            <FormattedMessage id="status.new" />
          </HeadButton>
        )}
      </SettingsHead>
      <Glide>
        <MarginPart margin={<FormattedMessage id="project.settings.statuses" />}>
          {statuses.map((s, at) => (
            <li key={s.id} className={rowClass} data-person-row data-glide={s.id}>
              <StatusBox category={s.category} colour={s.color} />
              <span className={wordsClass}>
                <span className={nameClass} title={s.name}>
                  {s.name}
                </span>
                {s.name !== formatMessage({ id: `category.${s.category}` }) && (
                  <span className={noteClass}>
                    <FormattedMessage id={`category.${s.category}`} />
                  </span>
                )}
              </span>
              <Menu
                name={s.name}
                align="end"
                trigger={
                  <button type="button" className={rowButtonClass} aria-label={formatMessage({ id: 'status.menu' }, { name: s.name })} data-status={s.id}>
                    <Icon name="dots-three" />
                  </button>
                }
              >
                <MenuItem icon="gear" onPick={() => begin('edit', s)}>
                  <FormattedMessage id="status.change" />
                </MenuItem>
                {at > 0 && (
                  <MenuItem icon="arrow-up" onPick={() => move(at, -1)}>
                    <FormattedMessage id="status.up" />
                  </MenuItem>
                )}
                {at < statuses.length - 1 && (
                  <MenuItem icon="arrow-down" onPick={() => move(at, 1)}>
                    <FormattedMessage id="status.down" />
                  </MenuItem>
                )}
                {statuses.length > 1 && (
                  <>
                    <MenuLine />
                    <MenuItem icon="trash" danger onPick={() => begin('delete', s)}>
                      <FormattedMessage id="status.delete" />
                    </MenuItem>
                  </>
                )}
              </Menu>
            </li>
          ))}
        </MarginPart>
      </Glide>
      {edit.show({ workspace, project, status: open.status, open: open.what === 'edit', onClose })}
      {open.status && remove.show({ workspace, project, status: open.status, open: open.what === 'delete', onClose })}
    </>
  )
}
