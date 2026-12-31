import { useQueryClient, useSuspenseQuery } from '@tanstack/react-query'
import { useState } from 'react'
import { FormattedMessage, useIntl } from 'react-intl'
import { ask } from '../../api/ask'
import type { FieldItem, WorkspaceBody } from '../../api/gen/types'
import { queries } from '../../api/queries'
import { useChange } from '../../api/useChange'
import { useDialog } from '../../api/useDialog'
import { Empty } from '../../ui/Empty'
import { Icon } from '../../ui/Icon'
import { Menu, MenuItem, MenuLine } from '../../ui/Menu'
import { say } from '../../ui/messages'
import { MarginPart } from '../../ui/small'
import { keepFocus } from '../../ui/useKeptFocus'
import { HeadButton } from '../navigation'
import { nameClass, noteClass, rowButtonClass, rowClass, wordsClass } from '../projects'
import { SettingsHead } from './SettingsHead'

/** The extra fields that the projects of a workspace can use. */
export function ExtraFields({ workspace }: { workspace: WorkspaceBody }) {
  const { data } = useSuspenseQuery(queries.fields(workspace.id))
  const client = useQueryClient()
  const [open, setOpen] = useState<{ isOpen: boolean; field?: FieldItem }>({ isOpen: false })
  const edit = useDialog(() => import('./FieldDialog').then(m => m.FieldDialog))
  const begin = (field?: FieldItem) => {
    setOpen({ isOpen: true, field })
    void edit.load()
  }
  const archive = useChange({
    mutationFn: ({ field, archived }: { field: FieldItem; archived: boolean }) =>
      ask('PATCH /workspaces/{workspace_id}/fields/{id}', { path: { workspace_id: workspace.id, id: field.id }, body: { archived } }),
    onSuccess: async (_, { field, archived }) => {
      await client.invalidateQueries({ queryKey: queries.fields(workspace.id).queryKey })
      keepFocus(`[data-field-menu="${field.id}"]`)
      if (!archived) return say(<FormattedMessage id="fields.back.done" values={{ name: field.name }} />)
      say(<FormattedMessage id="fields.archived" values={{ name: field.name }} />, { name: <FormattedMessage id="action.undo" />, run: () => archive.mutate({ field, archived: false }) })
    },
  })
  const [used, away] = [data.filter(f => !f.archived_at), data.filter(f => f.archived_at)]
  const rows = (fields: FieldItem[]) =>
    fields.map(field => (
      <FieldRow key={field.id} field={field}>
        {field.archived_at ? (
          <MenuItem icon="arrow-up" onPick={() => archive.mutate({ field, archived: false })}>
            <FormattedMessage id="fields.back" />
          </MenuItem>
        ) : (
          <>
            <MenuItem icon="gear" onPick={() => begin(field)}>
              <FormattedMessage id="fields.change" />
            </MenuItem>
            <MenuLine />
            <MenuItem icon="trash" onPick={() => archive.mutate({ field, archived: true })}>
              <FormattedMessage id="fields.archive" />
            </MenuItem>
          </>
        )}
      </FieldRow>
    ))
  return (
    <>
      <SettingsHead workspace={workspace}>
        <HeadButton icon="plus" working={edit.isLoading && !open.field} onClick={() => begin()}>
          <FormattedMessage id="fields.add" />
        </HeadButton>
      </SettingsHead>
      {used.length ? (
        <MarginPart margin={<FormattedMessage id="workspace.fields" />}>{rows(used)}</MarginPart>
      ) : (
        <MarginPart margin={<FormattedMessage id="workspace.fields" />} as="div">
          <Empty text={<FormattedMessage id="fields.empty" />} />
        </MarginPart>
      )}
      {away.length > 0 && <MarginPart margin={<FormattedMessage id="fields.archived.part" />}>{rows(away)}</MarginPart>}
      {edit.show({ workspace: workspace.id, field: open.field, open: open.isOpen, onClose: () => setOpen(old => ({ ...old, isOpen: false })) })}
    </>
  )
}

/** Its name, what it holds, and a menu. */
function FieldRow({ field: { id, name, kind, options }, children }: { field: FieldItem; children: React.ReactNode }) {
  const { formatMessage } = useIntl()
  const names = options.filter(o => !o.archived).map(o => o.name)
  return (
    <li className={rowClass} data-person-row data-field-row={name}>
      <span className={wordsClass}>
        <span className={nameClass} title={name}>
          {name}
        </span>
        <span className={`${noteClass} max-w-full min-w-0 truncate`} title={names.join(', ') || undefined}>
          <FormattedMessage id={`fields.kind.${kind}`} />
          {names.length > 0 && `: ${names.join(', ')}`}
        </span>
      </span>
      <Menu
        name={name}
        align="end"
        trigger={
          <button type="button" className={rowButtonClass} aria-label={formatMessage({ id: 'fields.menu' }, { name })} data-field-menu={id}>
            <Icon name="dots-three" />
          </button>
        }
      >
        {children}
      </Menu>
    </li>
  )
}
