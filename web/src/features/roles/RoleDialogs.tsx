import { useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { FormattedMessage, useIntl } from 'react-intl'
import { ask } from '../../api/ask'
import { fieldOf, Form, useFields } from '../../api/Form'
import type { RoleItem, WorkspaceBody } from '../../api/gen/types'
import { queries } from '../../api/queries'
import { isWithin, mayGive } from '../../api/roles'
import { useChange } from '../../api/useChange'
import { Dialog } from '../../ui/Dialog'
import { SelectField, TextField, TickBox } from '../../ui/fields'
import { say } from '../../ui/messages'
import { basis, fixed, groupsOf, toggled, type Permission } from './permissions'

type Props = { workspace: WorkspaceBody; open: boolean; onClose: () => void }
type Scope = RoleItem['scope']

const rowOf = (scope: Scope, role?: RoleItem) => () => document.querySelector<HTMLElement>(`[data-row-of="${role?.id}"]`) ?? document.querySelector<HTMLElement>(`[data-new-role=${scope}]`)

export function EditRole({ open, onClose, ...rest }: Props & { scope: Scope; role?: RoleItem }) {
  return (
    <Dialog title={<FormattedMessage id={rest.role ? 'roles.change' : `roles.new.${rest.scope}`} />} open={open} onClose={onClose} returnTo={rowOf(rest.scope, rest.role)}>
      <Fields onClose={onClose} {...rest} />
    </Dialog>
  )
}

function Fields({ workspace, scope, role, onClose }: Omit<Props, 'open'> & { scope: Scope; role?: RoleItem }) {
  const { formatMessage } = useIntl()
  const client = useQueryClient()
  /** In a project nobody has a right of their own here. Who may change roles for projects has all of them in the open ones. */
  const mine = scope === 'workspace' ? workspace.permissions : undefined
  const mayTick = (p: Permission) => p !== basis[scope] && (!mine || mine.includes(p))
  const begun = (role?.permissions ?? (scope === 'workspace' ? fixed.workspace.member : fixed.project.contributor)) as Permission[]
  const [chosen, setChosen] = useState(() => begun.filter(p => role || p === basis[scope] || mayTick(p)))
  const form = useFields({ name: role?.name ?? '' })
  const save = useChange({
    mutationFn: async ({ name }: { name: string }) => {
      const path = { workspace_id: workspace.id }
      if (role) await ask('PATCH /workspaces/{workspace_id}/roles/{id}', { path: { ...path, id: role.id }, body: { name, permissions: chosen } })
      else await ask('POST /workspaces/{workspace_id}/roles', { path, body: { scope, name, permissions: chosen } })
    },
    onSuccess: async (_, { name }) => {
      await client.invalidateQueries({ queryKey: queries.workspace(workspace.id).queryKey })
      onClose()
      say(<FormattedMessage id={role ? 'roles.saved' : 'roles.added'} values={{ name }} />)
    },
  })
  return (
    <Form form={form} onSend={save.mutateAsync} onCancel={onClose} action={<FormattedMessage id={role ? 'roles.save' : 'roles.add'} />}>
      <TextField label={formatMessage({ id: 'roles.name' })} help={formatMessage({ id: 'roles.name.help' })} autoComplete="off" maxLength={40} {...fieldOf(form, 'name', formatMessage({ id: 'roles.name.missing' }))} />
      {groupsOf(scope).map(([group, some]) => (
        <fieldset key={group} className="mt-4 min-w-0 border-0 p-0">
          <legend className="p-0 font-[600]">
            <FormattedMessage id={`roles.group.${group}`} />
          </legend>
          {some.map(p => (
            <TickBox
              key={p}
              label={<FormattedMessage id={`roles.can.${p}`} />}
              help={mayTick(p) ? undefined : <FormattedMessage id={p === basis[scope] ? 'roles.always' : 'roles.not_yours'} />}
              checked={chosen.includes(p)}
              disabled={!mayTick(p)}
              onChange={() => setChosen(toggled(chosen, p))}
            />
          ))}
        </fieldset>
      ))}
      {role && role.people > 0 && (
        <p className="mt-4 font-[500]">
          <FormattedMessage id="roles.at_once" values={{ people: role.people }} />
        </p>
      )}
    </Form>
  )
}

export function DeleteRole({ open, onClose, ...rest }: Props & { role: RoleItem; all: RoleItem[] }) {
  return (
    <Dialog title={<FormattedMessage id="roles.delete.title" values={{ name: rest.role.name }} />} open={open} onClose={onClose} returnTo={rowOf(rest.role.scope, rest.role)}>
      <Instead onClose={onClose} {...rest} />
    </Dialog>
  )
}

/** Who has the role gets another one. Somebody chooses it, because it can be more than they had. */
function Instead({ workspace, role, all, onClose }: Omit<Props, 'open'> & { role: RoleItem; all: RoleItem[] }) {
  const { formatMessage } = useIntl()
  const client = useQueryClient()
  const { scope } = role
  const isUsed = role.people > 0
  const form = useFields({ move_to: '' })
  const remove = useChange({
    mutationFn: ({ move_to }: { move_to: string }) => ask('DELETE /workspaces/{workspace_id}/roles/{id}', { path: { workspace_id: workspace.id, id: role.id }, query: move_to ? { move_to } : {} }),
    onSuccess: async () => {
      await client.invalidateQueries({ queryKey: queries.workspace(workspace.id).queryKey })
      onClose() // after its row is gone, which could otherwise take the focus with it
      say(<FormattedMessage id="roles.deleted" values={{ name: role.name }} />)
    },
  })
  const names = scope === 'project' ? (['manager', 'contributor', 'commenter', 'viewer'] as const) : (['admin', 'member', 'guest'] as const)
  const own = scope === 'project' ? all.filter(r => r.scope === scope) : mayGive(all, scope, workspace.permissions)
  const given = names.filter(n => n !== 'admin' || isWithin([...fixed.workspace.admin], workspace.permissions))
  return (
    <Form form={form} onSend={remove.mutateAsync} kind="delete" action={<FormattedMessage id="roles.delete" />} onCancel={onClose}>
      <p className="mt-3">
        <FormattedMessage id={isUsed ? 'roles.delete.used' : 'roles.delete.free'} values={{ people: role.people }} />
      </p>
      {isUsed && (
        <SelectField label={formatMessage({ id: 'roles.move_to' })} {...fieldOf(form, 'move_to', formatMessage({ id: 'roles.move_to.missing' }))}>
          <option value="">{formatMessage({ id: 'roles.move_to.none' })}</option>
          {given.map(n => (
            <option key={n} value={n}>
              {formatMessage({ id: `role.${n}` })}
            </option>
          ))}
          {own
            .filter(r => r.id !== role.id)
            .map(r => (
              <option key={r.id} value={r.id}>
                {r.name}
              </option>
            ))}
        </SelectField>
      )}
    </Form>
  )
}
