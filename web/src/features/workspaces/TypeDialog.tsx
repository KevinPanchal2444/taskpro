import { useQueryClient } from '@tanstack/react-query'
import { FormattedMessage, useIntl } from 'react-intl'
import { ask } from '../../api/ask'
import { fieldOf, Form, useSettings } from '../../api/Form'
import type { PostApiV1WorkspacesByWorkspaceIdTaskTypesRequest as Values, TaskTypeItem } from '../../api/gen/types'
import { queries } from '../../api/queries'
import { useChange } from '../../api/useChange'
import { useKeys } from '../../api/useKeys'
import { Colours } from '../../ui/Colours'
import { Dialog } from '../../ui/Dialog'
import { TextField } from '../../ui/fields'
import { Icon } from '../../ui/Icon'
import { say } from '../../ui/messages'

type Props = { workspace: string; type?: TaskTypeItem; open: boolean; onClose: () => void }

const symbols = [
  'check', 'bug', 'lightbulb', 'flag', 'star', 'target', 'wrench', 'rocket', 'file-text', 'book-open', 'question', 'warning',
  'chat-circle', 'envelope-simple', 'phone', 'calendar-blank', 'users-three', 'shield-check', 'lock-simple', 'gear', 'flask', 'paint-brush', 'truck', 'shopping-cart',
] as const

/** For a new type of tasks, and for one that is there already. */
export function TypeDialog({ type, open, onClose, workspace }: Props) {
  const back = () => document.querySelector<HTMLElement>(`[data-type-menu="${type?.id}"]`)
  return (
    <Dialog title={<FormattedMessage id={type ? 'types.change' : 'types.new'} />} open={open} onClose={onClose} returnTo={back}>
      <Fields {...{ workspace, type, onClose }} />
    </Dialog>
  )
}

function Fields({ workspace, type, onClose }: Omit<Props, 'open'>) {
  const { formatMessage } = useIntl()
  const client = useQueryClient()
  const { name = '', icon = 'star', color = 'blue' } = type ?? {}
  const { form, typed } = useSettings<Values>({ name, icon: icon as Values['icon'], color })
  const withKey = useKeys()
  const save = useChange({
    mutationFn: async (values: Values) => {
      if (type) await ask('PATCH /workspaces/{workspace_id}/task-types/{id}', { path: { workspace_id: workspace, id: type.id }, body: typed(values) })
      else await withKey(values, idempotencyKey => ask('POST /workspaces/{workspace_id}/task-types', { path: { workspace_id: workspace }, body: values, idempotencyKey }))
    },
    onSuccess: async (_, values) => {
      await client.invalidateQueries({ queryKey: queries.taskTypes(workspace).queryKey })
      onClose()
      say(<FormattedMessage id={type ? 'types.saved' : 'types.added'} values={{ name: values.name.trim() }} />)
    },
  })
  return (
    <Form form={form} onSend={save.mutateAsync} onCancel={onClose} action={<FormattedMessage id={type ? 'types.save' : 'types.new'} />}>
      <TextField label={formatMessage({ id: 'types.name' })} autoComplete="off" maxLength={40} {...fieldOf(form, 'name', formatMessage({ id: 'types.name.missing' }))} />
      <fieldset className="mt-2 min-w-0 border-0 p-0">
        <legend className="pb-[0.375rem] font-[500]">
          <FormattedMessage id="types.symbol" />
        </legend>
        <div className="grid grid-cols-[repeat(auto-fill,minmax(2.75rem,1fr))]">
          {symbols.map(s => (
            <label key={s} title={formatMessage({ id: `types.symbol.${s}` })} className="relative grid min-h-[2.75rem] place-items-center rounded-control text-muted hover:bg-hover has-checked:bg-selected has-checked:text-ink">
              {/* It lies over the symbol, so that its frame shows where the focus is. Without colours of our own the circle shows what is chosen. */}
              <input
                type="radio"
                value={s}
                aria-label={formatMessage({ id: `types.symbol.${s}` })}
                className="absolute inset-0 m-0 size-full appearance-none rounded-control checked:inset-ring-2 checked:inset-ring-action forced-colors:size-[1rem] forced-colors:appearance-auto"
                {...form.register('icon')}
              />
              <Icon name={s} />
            </label>
          ))}
        </div>
      </fieldset>
      <Colours label={<FormattedMessage id="types.colour" />} {...form.register('color')} />
    </Form>
  )
}
