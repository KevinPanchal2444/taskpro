import { useQueryClient } from '@tanstack/react-query'
import { FormattedMessage, useIntl } from 'react-intl'
import { ask } from '../../api/ask'
import { fieldOf, Form, useSettings } from '../../api/Form'
import type { ProjectBody, StatusItem, WorkspaceBody } from '../../api/gen/types'
import { queries } from '../../api/queries'
import { useChange } from '../../api/useChange'
import { useKeys } from '../../api/useKeys'
import { Dialog } from '../../ui/Dialog'
import { SelectField, TextField } from '../../ui/fields'
import { say } from '../../ui/messages'
import { SwatchLabel } from '../../ui/small'

type Props = { workspace: WorkspaceBody; project: ProjectBody; status?: StatusItem; open: boolean; onClose: () => void }
type Values = Pick<StatusItem, 'name' | 'category' | 'color'>

const categories = ['backlog', 'todo', 'in_progress', 'done', 'cancelled'] as const
const colours = ['gray', 'blue', 'cyan', 'green', 'amber', 'red', 'pink', 'violet'] as const

/** For a new status, and for one that is there already. */
export function StatusDialog({ status, open, onClose, ...rest }: Props) {
  const back = () => document.querySelector<HTMLElement>(`[data-status="${status?.id}"]`)
  return (
    <Dialog title={<FormattedMessage id={status ? 'status.change' : 'status.new'} />} open={open} onClose={onClose} returnTo={back}>
      <Fields status={status} onClose={onClose} {...rest} />
    </Dialog>
  )
}

function Fields({ workspace, project, status, onClose }: Omit<Props, 'open'>) {
  const { formatMessage } = useIntl()
  const client = useQueryClient()
  const { name = '', category = 'in_progress', color = 'blue' } = status ?? {}
  const { form, typed } = useSettings<Values>({ name, category, color })
  const withKey = useKeys()
  const save = useChange({
    mutationFn: async (values: Values) => {
      if (status) await ask('PATCH /workspaces/{workspace_id}/statuses/{id}', { path: { workspace_id: workspace.id, id: status.id }, body: typed(values) })
      else await withKey(values, idempotencyKey => ask('POST /workspaces/{workspace_id}/projects/{id}/statuses', { path: { workspace_id: workspace.id, id: project.id }, body: values, idempotencyKey }))
    },
    onSuccess: async (_, values) => {
      await client.invalidateQueries({ queryKey: queries.project(workspace.id, project.id).queryKey })
      onClose()
      say(<FormattedMessage id={status ? 'status.saved' : 'status.added'} values={{ name: values.name.trim() }} />)
    },
  })
  return (
    <Form form={form} onSend={save.mutateAsync} onCancel={onClose} action={<FormattedMessage id={status ? 'status.save' : 'status.new'} />}>
      <TextField label={formatMessage({ id: 'status.name' })} autoComplete="off" {...fieldOf(form, 'name', formatMessage({ id: 'status.name.missing' }))} />
      <SelectField label={formatMessage({ id: 'status.category' })} help={formatMessage({ id: 'status.category.help' })} {...fieldOf(form, 'category')}>
        {categories.map(c => (
          <option key={c} value={c}>
            {formatMessage({ id: `category.${c}` })}
          </option>
        ))}
      </SelectField>
      <fieldset className="mt-4 min-w-0 border-0 p-0">
        <legend className="pb-[0.375rem] font-[500]">
          <FormattedMessage id="status.colour" />
        </legend>
        <div className="grid grid-cols-[repeat(auto-fill,minmax(7rem,1fr))]">
          {colours.map(c => (
            <label key={c} className="flex min-h-[2.25rem] items-center gap-2">
              <input type="radio" value={c} {...form.register('color')} />
              <SwatchLabel name={formatMessage({ id: `colour.${c}` })} colour={c} />
            </label>
          ))}
        </div>
      </fieldset>
    </Form>
  )
}
