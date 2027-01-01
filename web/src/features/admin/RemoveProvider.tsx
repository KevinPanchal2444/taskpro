import { useQueryClient } from '@tanstack/react-query'
import { FormattedMessage } from 'react-intl'
import { ask } from '../../api/ask'
import { Form, useFields } from '../../api/Form'
import type { ProviderItem } from '../../api/gen/types'
import { queries } from '../../api/queries'
import { useChange } from '../../api/useChange'
import { Dialog } from '../../ui/Dialog'
import { say } from '../../ui/messages'

/** Says what it means for the people before it happens. */
export function RemoveProvider({ provider: { id, name, people }, open, onClose }: { provider: ProviderItem; open: boolean; onClose: () => void }) {
  const client = useQueryClient()
  const form = useFields({})
  const back = () => document.querySelector<HTMLElement>(`[data-provider-menu="${id}"]`) ?? document.querySelector('main')
  const remove = useChange({
    mutationFn: () => ask('DELETE /admin/providers/{id}', { path: { id } }),
    onSuccess: async () => {
      onClose()
      await client.invalidateQueries({ queryKey: queries.providers.queryKey })
      void client.invalidateQueries({ queryKey: queries.about.queryKey })
      say(<FormattedMessage id="admin.provider.removed" values={{ name }} />)
    },
  })
  return (
    <Dialog title={<FormattedMessage id="admin.provider.remove.title" values={{ name }} />} open={open} onClose={onClose} returnTo={back}>
      <Form form={form} onSend={() => remove.mutateAsync()} kind="delete" action={<FormattedMessage id="admin.provider.remove" />} onCancel={onClose}>
        <p className="mt-3">
          <FormattedMessage id="admin.provider.remove.text" values={{ people }} />
        </p>
      </Form>
    </Dialog>
  )
}
