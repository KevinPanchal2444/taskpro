import { useQueryClient } from '@tanstack/react-query'
import { useNavigate } from '@tanstack/react-router'
import { FormattedMessage, useIntl } from 'react-intl'
import { ask } from '../api/ask'
import { Form, useFields } from '../api/Form'
import { queries } from '../api/queries'
import { useChange } from '../api/useChange'
import { WorkspaceFields } from '../features/workspaces'
import { Entrance } from './Entrance'

export function NewWorkspace() {
  const client = useQueryClient()
  const navigate = useNavigate()
  const form = useFields({ name: '', slug: '' })
  const create = useChange({
    mutationFn: (body: { name: string; slug: string }) => ask('POST /workspaces', { body }),
    onSuccess: async ({ slug }) => {
      await client.invalidateQueries({ queryKey: queries.me.queryKey, exact: true, refetchType: 'all' })
      await navigate({ to: '/w/$slug', params: { slug } })
    },
  })
  return (
    <Entrance title={useIntl().formatMessage({ id: 'workspace.new' })}>
      <Form form={form} onSend={create.mutateAsync} onCancel={() => navigate({ to: '/' })} action={<FormattedMessage id="workspace.create" />}>
        <WorkspaceFields form={form} name="name" slug="slug" isNew />
      </Form>
    </Entrance>
  )
}
