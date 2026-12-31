import { useQueryClient, useSuspenseQuery } from '@tanstack/react-query'
import { FormattedMessage, useIntl } from 'react-intl'
import { ask } from '../../api/ask'
import type { ProjectBody, UsedField, WorkspaceBody } from '../../api/gen/types'
import { queries } from '../../api/queries'
import { useChange } from '../../api/useChange'
import { Empty } from '../../ui/Empty'
import { Icon } from '../../ui/Icon'
import { Menu, MenuAction, MenuItem, MenuLine, MenuTick } from '../../ui/Menu'
import { announce, say } from '../../ui/messages'
import { MarginPart } from '../../ui/small'
import { keepFocus } from '../../ui/useKeptFocus'
import { HeadButton } from '../navigation'
import { extrasOf } from '../tasks'
import { nameClass, noteClass, rowButtonClass, rowClass, wordsClass } from './looks'
import { SettingsHead } from './SettingsHead'

/** The extra fields of the workspace that this project uses, in the order in which its tasks show them. */
export function UsedFields({ workspace, project }: { workspace: WorkspaceBody; project: ProjectBody }) {
  const { formatMessage } = useIntl()
  const client = useQueryClient()
  const { data } = useSuspenseQuery(queries.fields(workspace.id))
  const used = extrasOf(project)
  const free = data.filter(f => !f.archived_at && !used.some(u => u.id === f.id))
  const path = (field_id: string) => ({ workspace_id: workspace.id, id: project.id, field_id })
  const put = (id: string, position: number, required: boolean) => ask('PUT /workspaces/{workspace_id}/projects/{id}/fields/{field_id}', { path: path(id), body: { position, required } })
  const change = useChange({
    mutationFn: async ({ run }: { run: () => Promise<unknown>; focus: string; done: () => void }) => run(),
    onSuccess: async (_, { focus, done }) => {
      await client.invalidateQueries({ queryKey: queries.project(workspace.id, project.id).queryKey })
      keepFocus(`[data-field-menu="${focus}"]`)
      done()
    },
  })
  /** All places anew, because two fields may have had the same one. */
  const move = (field: UsedField, by: 1 | -1) => {
    const at = used.indexOf(field)
    const now = used.toSpliced(at, 1).toSpliced(at + by, 0, field)
    const run = async () => {
      for (const [place, f] of now.entries()) if (f.position !== place) await put(f.id, place, f.required)
    }
    change.mutate({ run, focus: field.id, done: () => announce(formatMessage({ id: 'fields.moved' }, { name: field.name, place: at + by + 1, count: used.length })) })
  }
  const add = ({ id, name }: { id: string; name: string }, position = (used.at(-1)?.position ?? -1) + 1, required = false) =>
    change.mutate({ run: () => put(id, position, required), focus: id, done: () => say(<FormattedMessage id="fields.used" values={{ name }} />) })
  const need = ({ id, name, position }: UsedField, required: boolean) =>
    change.mutate({ run: () => put(id, position, required), focus: id, done: () => say(<FormattedMessage id={required ? 'fields.required.on' : 'fields.required.off'} values={{ name }} />) })
  const drop = (field: UsedField) =>
    change.mutate({
      run: () => ask('DELETE /workspaces/{workspace_id}/projects/{id}/fields/{field_id}', { path: path(field.id) }),
      focus: field.id,
      done: () => say(<FormattedMessage id="fields.unused" values={{ name: field.name }} />, { name: <FormattedMessage id="action.undo" />, run: () => add(field, field.position, field.required) }),
    })
  return (
    <>
      <SettingsHead workspace={workspace} project={project} page="fields">
        <Menu
          name={formatMessage({ id: 'fields.use' })}
          align="end"
          trigger={
            <HeadButton icon="plus" working={change.isPending}>
              <FormattedMessage id="fields.use" />
            </HeadButton>
          }
        >
          {free.map(f => (
            <MenuAction key={f.id} onPick={() => add(f)}>
              <span className="min-w-0 wrap-anywhere">{f.name}</span>
              <span className="ms-auto ps-4 text-muted">
                <FormattedMessage id={`fields.kind.${f.kind}`} />
              </span>
            </MenuAction>
          ))}
          {!free.length && (
            <p className="max-w-[18rem] p-2 text-muted">
              <FormattedMessage id={data.some(f => !f.archived_at) ? 'fields.project.none_left' : 'fields.project.none_yet'} />
            </p>
          )}
        </Menu>
      </SettingsHead>
      {!used.length ? (
        <MarginPart margin={<FormattedMessage id="project.settings.fields" />} as="div">
          <Empty text={<FormattedMessage id="fields.project.empty" />} />
        </MarginPart>
      ) : (
        <MarginPart margin={<FormattedMessage id="project.settings.fields" />}>
          {used.map((f, at) => (
            <li key={f.id} className={rowClass} data-person-row data-field-row={f.name}>
              <span className={wordsClass}>
                <span className={nameClass} title={f.name}>
                  {f.name}
                </span>
                <span className={noteClass}>
                  <FormattedMessage id={`fields.kind.${f.kind}`} />
                  {f.required && (
                    <>
                      {' · '}
                      <FormattedMessage id="fields.required" />
                    </>
                  )}
                </span>
              </span>
              <Menu
                name={f.name}
                align="end"
                trigger={
                  <button type="button" className={rowButtonClass} aria-label={formatMessage({ id: 'fields.menu' }, { name: f.name })} data-field-menu={f.id}>
                    <Icon name="dots-three" />
                  </button>
                }
              >
                <MenuTick isOn={f.required} onPick={isOn => need(f, isOn)}>
                  <FormattedMessage id="fields.required.tick" />
                </MenuTick>
                {at > 0 && (
                  <MenuItem icon="arrow-up" onPick={() => move(f, -1)}>
                    <FormattedMessage id="fields.up" />
                  </MenuItem>
                )}
                {at < used.length - 1 && (
                  <MenuItem icon="arrow-down" onPick={() => move(f, 1)}>
                    <FormattedMessage id="fields.down" />
                  </MenuItem>
                )}
                <MenuLine />
                <MenuItem icon="x" onPick={() => drop(f)}>
                  <FormattedMessage id="fields.unuse" />
                </MenuItem>
              </Menu>
            </li>
          ))}
        </MarginPart>
      )}
    </>
  )
}
