import { useQueryClient, useSuspenseQuery } from '@tanstack/react-query'
import { useNavigate } from '@tanstack/react-router'
import { FormattedList, FormattedMessage, useIntl } from 'react-intl'
import { ask } from '../../api/ask'
import { fieldOf, Form, useFields } from '../../api/Form'
import type { AccountItem } from '../../api/gen/types'
import { queries } from '../../api/queries'
import { RequestFault } from '../../api/request'
import { useChange } from '../../api/useChange'
import { Button, endsClass } from '../../ui/Button'
import { Dialog } from '../../ui/Dialog'
import { TextField, Wrong } from '../../ui/fields'
import { say } from '../../ui/messages'

export type AccountChange = 'deactivate' | 'delete' | 'sign_out' | 'second_step' | 'admin' | 'no_admin'

const send = (what: AccountChange, { id, only_owner_of }: AccountItem) => {
  const path = { id }
  switch (what) {
    case 'deactivate':
      // The dialog has named the workspaces that will have no owner.
      return ask('PATCH /admin/people/{id}', { path, body: { active: false, without_owner: only_owner_of.map(w => w.id) } })
    case 'delete':
      return ask('DELETE /admin/people/{id}', { path, query: { workspaces: only_owner_of.map(w => w.id) } })
    case 'sign_out':
      return ask('POST /admin/people/{id}/end-sessions', { path })
    case 'second_step':
      return ask('POST /admin/people/{id}/reset-totp', { path })
    default:
      return ask('PATCH /admin/people/{id}', { path, body: { is_instance_admin: what === 'admin' } })
  }
}

/** Says what it means for the person before it happens. */
export function ChangeAccount({ what, person, open, onClose }: { what: AccountChange; person: AccountItem; open: boolean; onClose: () => void }) {
  const client = useQueryClient()
  const navigate = useNavigate()
  const form = useFields({ email: '' })
  const { formatMessage } = useIntl()
  const isMe = useSuspenseQuery(queries.me).data.id === person.id
  const { id, name, email, only_owner_of: owned } = person
  const inTheWay = what === 'delete' ? owned.filter(w => !w.alone) : []
  const names = (some: typeof owned) => <FormattedList value={some.map(w => w.name)} />
  const back = () => document.querySelector<HTMLElement>(`[data-account-menu="${id}"]`) ?? document.querySelector('main')
  const change = useChange({
    mutationFn: async () => {
      try {
        await send(what, person)
      } catch (e) {
        // Somebody has just left a workspace of this person. With the new list the dialog names it.
        if (!(e instanceof RequestFault) || !['last_owner', ...(what === 'delete' ? ['validation_failed'] : [])].includes(e.code)) throw e
        await client.invalidateQueries({ queryKey: ['admin', 'people'] })
        throw new RequestFault('conflict')
      }
    },
    onSuccess: async () => {
      const ownerless = what === 'deactivate' ? owned[0] : undefined
      onClose()
      if (isMe && what === 'no_admin') {
        await navigate({ to: '/' })
        await client.invalidateQueries({ queryKey: queries.me.queryKey, exact: true })
      } else await client.invalidateQueries({ queryKey: ['admin', 'people'] })
      say(
        <FormattedMessage id={`admin.person.${what}.done`} values={{ name }} />,
        ownerless && { name: <FormattedMessage id="admin.workspace.name_owner" />, run: () => void navigate({ to: '/admin/$page', params: { page: 'workspaces' }, search: { q: ownerless.name } }) },
      )
    },
  })
  return (
    <Dialog title={<FormattedMessage id={`admin.person.${what}.title`} values={{ name }} />} open={open} onClose={onClose} returnTo={back}>
      {inTheWay.length > 0 ? (
        <>
          <div className="mt-3 *:items-start *:p-0" data-in-the-way>
            <Wrong>
              <FormattedMessage id="admin.person.delete.owner" values={{ count: inTheWay.length, name, workspaces: names(inTheWay) }} />
            </Wrong>
          </div>
          <div className={endsClass}>
            <Button onClick={onClose}>
              <FormattedMessage id="action.close" />
            </Button>
          </div>
        </>
      ) : (
        <Form form={form} onSend={() => change.mutateAsync()} kind={what === 'deactivate' || what === 'delete' ? 'delete' : 'main'} action={<FormattedMessage id={`admin.person.${what}`} />} onCancel={onClose}>
          <p className="mt-3">
            <FormattedMessage id={`admin.person.${what}.text`} values={{ name }} />
          </p>
          {what === 'deactivate' && owned.length > 0 && (
            <div className="mt-3 *:items-start *:p-0" data-ownerless>
              <Wrong>
                <FormattedMessage id="admin.person.deactivate.owner" values={{ count: owned.length, name, workspaces: names(owned) }} />
              </Wrong>
            </div>
          )}
          {what === 'delete' && owned.length > 0 && (
            <div className="mt-3 *:items-start *:p-0" data-alone>
              <Wrong>
                <FormattedMessage id="admin.person.delete.alone" values={{ count: owned.length, workspaces: names(owned) }} />
              </Wrong>
            </div>
          )}
          {what === 'delete' && (
            <TextField
              label={formatMessage({ id: 'admin.person.delete.address' }, { address: email })}
              autoComplete="off"
              {...fieldOf(form, 'email', value => (value.trim().toLowerCase() === email ? undefined : formatMessage({ id: 'admin.person.delete.address.wrong' }, { address: email })))}
            />
          )}
        </Form>
      )}
    </Dialog>
  )
}
