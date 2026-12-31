import { useQueryClient, useSuspenseQuery } from '@tanstack/react-query'
import { useState } from 'react'
import { FormattedMessage, useIntl } from 'react-intl'
import { ask } from '../../api/ask'
import type { PatchApiV1WorkspacesByWorkspaceIdTaskTypesByIdRequest as Change, TaskTypeItem, WorkspaceBody } from '../../api/gen/types'
import { queries } from '../../api/queries'
import { Reason } from '../../api/Reason'
import { useChange } from '../../api/useChange'
import { useDialog } from '../../api/useDialog'
import { Glide } from '../../ui/Glide'
import { Icon } from '../../ui/Icon'
import { Menu, MenuItem, MenuLine } from '../../ui/Menu'
import { complain, say } from '../../ui/messages'
import { MarginPart } from '../../ui/small'
import { swatch } from '../../ui/StatusBox'
import { keepFocus } from '../../ui/useKeptFocus'
import { HeadButton } from '../navigation'
import { nameClass, noteClass, rowButtonClass, rowClass, wordsClass } from '../projects'
import { SettingsHead } from './SettingsHead'

const mostTypes = 30

/** The types of tasks of a workspace, in the order in which one chooses them. One of them is the default. */
export function Types({ workspace }: { workspace: WorkspaceBody }) {
  const { data } = useSuspenseQuery(queries.taskTypes(workspace.id))
  const client = useQueryClient()
  const [open, setOpen] = useState<{ isOpen: boolean; type?: TaskTypeItem }>({ isOpen: false })
  const edit = useDialog(() => import('./TypeDialog').then(m => m.TypeDialog))
  const begin = (type?: TaskTypeItem) => {
    setOpen({ isOpen: true, type })
    void edit.load()
  }
  const [used, away] = [data.filter(t => !t.archived_at), data.filter(t => t.archived_at)]
  const change = useChange({
    mutationFn: ({ type, body }: { type: TaskTypeItem; body: Change }) => ask('PATCH /workspaces/{workspace_id}/task-types/{id}', { path: { workspace_id: workspace.id, id: type.id }, body }),
    onSuccess: async (_, { type, body: { position, is_default, archived } }) => {
      await client.invalidateQueries({ queryKey: queries.taskTypes(workspace.id).queryKey })
      keepFocus(`[data-type-menu="${type.id}"]`)
      const { name } = type
      if (position) say(<FormattedMessage id="types.moved" values={{ name, place: position, count: used.length }} />)
      else if (is_default) say(<FormattedMessage id="types.default.done" values={{ name }} />)
      else if (!archived) say(<FormattedMessage id="types.back.done" values={{ name }} />)
      else say(<FormattedMessage id="types.archived" values={{ name }} />, { name: <FormattedMessage id="action.undo" />, run: () => change.mutate({ type, body: { archived: false } }) })
    },
    onError: fault => complain(<Reason fault={fault} changing />),
  })
  return (
    <>
      <SettingsHead workspace={workspace}>
        {used.length < mostTypes && (
          <HeadButton icon="plus" working={edit.isLoading && !open.type} onClick={() => begin()}>
            <FormattedMessage id="types.new" />
          </HeadButton>
        )}
      </SettingsHead>
      <Glide>
        <MarginPart margin={<FormattedMessage id="workspace.types" />}>
          {used.map((type, at) => (
            <TypeRow key={type.id} type={type}>
              <MenuItem icon="gear" onPick={() => begin(type)}>
                <FormattedMessage id="types.change" />
              </MenuItem>
              {at > 0 && (
                <MenuItem icon="arrow-up" onPick={() => change.mutate({ type, body: { position: at } })}>
                  <FormattedMessage id="types.up" />
                </MenuItem>
              )}
              {at < used.length - 1 && (
                <MenuItem icon="arrow-down" onPick={() => change.mutate({ type, body: { position: at + 2 } })}>
                  <FormattedMessage id="types.down" />
                </MenuItem>
              )}
              {!type.is_default && (
                <>
                  <MenuItem icon="check" onPick={() => change.mutate({ type, body: { is_default: true } })}>
                    <FormattedMessage id="types.default" />
                  </MenuItem>
                  <MenuLine />
                  <MenuItem icon="trash" onPick={() => change.mutate({ type, body: { archived: true } })}>
                    <FormattedMessage id="types.archive" />
                  </MenuItem>
                </>
              )}
            </TypeRow>
          ))}
        </MarginPart>
      </Glide>
      {away.length > 0 && (
        <MarginPart margin={<FormattedMessage id="types.archived.part" />}>
          {away.map(type => (
            <TypeRow key={type.id} type={type}>
              <MenuItem icon="arrow-up" onPick={() => change.mutate({ type, body: { archived: false } })}>
                <FormattedMessage id="types.back" />
              </MenuItem>
            </TypeRow>
          ))}
        </MarginPart>
      )}
      {edit.show({ workspace: workspace.id, type: open.type, open: open.isOpen, onClose: () => setOpen(old => ({ ...old, isOpen: false })) })}
    </>
  )
}

/** Its symbol, its name, whether new tasks get it, and a menu. */
function TypeRow({ type: { id, name, icon, color, is_default }, children }: { type: TaskTypeItem; children: React.ReactNode }) {
  const { formatMessage } = useIntl()
  return (
    <li className={rowClass} data-person-row data-glide={id} data-type-row={name}>
      <span className="text-(--c)" style={swatch(color)}>
        <Icon name={icon} />
      </span>
      <span className={wordsClass}>
        <span className={nameClass} title={name}>
          {name}
        </span>
        {is_default && (
          <span className={noteClass}>
            <FormattedMessage id="types.default.note" />
          </span>
        )}
      </span>
      <Menu
        name={name}
        align="end"
        trigger={
          <button type="button" className={rowButtonClass} aria-label={formatMessage({ id: 'types.menu' }, { name })} data-type-menu={id}>
            <Icon name="dots-three" />
          </button>
        }
      >
        {children}
      </Menu>
    </li>
  )
}
