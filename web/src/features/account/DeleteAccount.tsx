import { queryOptions, useQueryClient, useSuspenseQuery } from '@tanstack/react-query'
import { FormattedList, FormattedMessage, useIntl } from 'react-intl'
import { Area } from '../../api/Area'
import { ask, signOut } from '../../api/ask'
import { fieldOf, Form, useFields } from '../../api/Form'
import { attempt } from '../../api/kept'
import { queries } from '../../api/queries'
import { RequestFault } from '../../api/request'
import { useChange } from '../../api/useChange'
import { Button, endsClass } from '../../ui/Button'
import { Dialog } from '../../ui/Dialog'
import { TextField, Wrong } from '../../ui/fields'
import { accountDeleted } from './deleted'

// Asked anew each time the dialog opens, because others can join or leave a workspace at any moment.
const before = queryOptions({ queryKey: ['me', 'delete'], queryFn: ({ signal }) => ask('GET /me/delete', { signal }), staleTime: 0, gcTime: 0 })

export const DeleteAccount = ({ open, onClose }: { open: boolean; onClose: () => void }) => (
  <Dialog title={<FormattedMessage id="data.delete.title" />} open={open} onClose={onClose}>
    <Area failed={<FormattedMessage id="data.delete.failed" />}>
      <What onClose={onClose} />
    </Area>
  </Dialog>
)

/** Says what will happen. Nothing of it can be taken back. */
function What({ onClose }: { onClose: () => void }) {
  const { formatMessage } = useIntl()
  const client = useQueryClient()
  const { email } = useSuspenseQuery(queries.me).data
  const { only_owner_of: owned, is_last_admin } = useSuspenseQuery(before).data
  const alone = owned.filter(w => w.alone)
  const others = owned.filter(w => !w.alone)
  const form = useFields({ email: '' })
  const remove = useChange({
    mutationFn: async () => {
      try {
        await ask('POST /me/delete', { body: { workspaces: alone.map(w => w.id) } })
      } catch (e) {
        // Somebody has just joined or left. The dialog then says what holds now.
        if (!(e instanceof RequestFault) || !['last_owner', 'validation_failed'].includes(e.code)) throw e
        await client.invalidateQueries({ queryKey: before.queryKey })
        throw new RequestFault('conflict')
      }
    },
    onSuccess: async () => {
      attempt(() => sessionStorage.setItem(accountDeleted, 'yes'))
      await signOut() // in all tabs
    },
  })
  const names = (some: typeof owned) => <FormattedList value={some.map(w => w.name)} />
  if (others.length || is_last_admin)
    return (
      <>
        <div className="mt-3 *:items-start *:p-0" data-in-the-way>
          <Wrong>
            {others.length ? <FormattedMessage id="data.delete.owner" values={{ count: others.length, workspaces: names(others) }} /> : <FormattedMessage id="data.delete.admin" />}
          </Wrong>
        </div>
        <div className={endsClass}>
          <Button onClick={onClose}>
            <FormattedMessage id="action.close" />
          </Button>
        </div>
      </>
    )
  return (
    <Form form={form} onSend={() => remove.mutateAsync()} kind="delete" action={<FormattedMessage id="data.delete.begin" />} onCancel={onClose}>
      <p className="mt-3">
        <FormattedMessage id="data.delete.text" />
      </p>
      <p className="mt-3">
        <FormattedMessage id="data.delete.stays" />
      </p>
      {alone.length > 0 && (
        <div className="mt-3 *:items-start *:p-0" data-alone>
          <Wrong>
            <FormattedMessage id="data.delete.alone" values={{ count: alone.length, workspaces: names(alone) }} />
          </Wrong>
        </div>
      )}
      <TextField
        label={formatMessage({ id: 'data.delete.address' }, { address: email })}
        autoComplete="off"
        {...fieldOf(form, 'email', value => (value.trim().toLowerCase() === email ? undefined : formatMessage({ id: 'data.delete.address.wrong' }, { address: email })))}
      />
    </Form>
  )
}
