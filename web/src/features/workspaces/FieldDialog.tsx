import { useQueryClient } from '@tanstack/react-query'
import { useId, useRef, useState } from 'react'
import { FormattedMessage, useIntl } from 'react-intl'
import { ask } from '../../api/ask'
import { fieldOf, Form, useSettings } from '../../api/Form'
import type { FieldItem, FieldOption } from '../../api/gen/types'
import { queries } from '../../api/queries'
import { useChange } from '../../api/useChange'
import { useKeys } from '../../api/useKeys'
import { Button, IconButton } from '../../ui/Button'
import { Dialog } from '../../ui/Dialog'
import { controlClass, SelectField, TextField, Wrong } from '../../ui/fields'
import { say } from '../../ui/messages'

type Props = { workspace: string; field?: FieldItem; open: boolean; onClose: () => void }
/** One that is new has no id yet, but a key, so that its line stays the same while others go. */
type Line = { key: number; id?: string; name: string; color: FieldOption['color'] }
type Values = { name: string; kind: FieldItem['kind'] }

const kinds: FieldItem['kind'][] = ['text', 'number', 'date', 'select', 'multi_select', 'checkbox', 'person', 'url']
const colours = ['gray', 'blue', 'cyan', 'green', 'amber', 'red', 'pink', 'violet'] as const
const mostOptions = 100

/** For a new field, and for one that is there already. */
export function FieldDialog({ field, open, onClose, ...rest }: Props) {
  const back = () => document.querySelector<HTMLElement>(`[data-field-menu="${field?.id}"]`)
  return (
    <Dialog title={<FormattedMessage id={field ? 'fields.change' : 'fields.add'} />} open={open} onClose={onClose} returnTo={back}>
      <Fields field={field} onClose={onClose} {...rest} />
    </Dialog>
  )
}

function Fields({ workspace, field, onClose }: Omit<Props, 'open'>) {
  const { formatMessage } = useIntl()
  const client = useQueryClient()
  const { form } = useSettings<Values>({ name: field?.name ?? '', kind: field?.kind ?? 'text' })
  const [lines, setLines] = useState<Line[]>(() => field?.options.filter(o => !o.archived).map((o, key) => ({ key, id: o.id, name: o.name, color: o.color })) ?? [])
  const [wrong, setWrong] = useState<'fields.option.missing' | 'fields.option.none'>()
  const withKey = useKeys()
  const kind = field?.kind ?? form.watch('kind')
  const hasOptions = kind === 'select' || kind === 'multi_select'
  const save = useChange({
    mutationFn: async ({ name }: Values) => {
      const options = hasOptions ? lines.map(({ id, name, color }) => ({ ...(id && { id }), name: name.trim(), color })) : []
      if (field) await ask('PATCH /workspaces/{workspace_id}/fields/{id}', { path: { workspace_id: workspace, id: field.id }, body: { name, ...(hasOptions && { options }) } })
      else {
        const body = { name, kind, options }
        await withKey(body, idempotencyKey => ask('POST /workspaces/{workspace_id}/fields', { path: { workspace_id: workspace }, body, idempotencyKey }))
      }
    },
    onSuccess: async (_, { name }) => {
      await client.invalidateQueries({ queryKey: queries.fields(workspace).queryKey })
      onClose()
      say(<FormattedMessage id={field ? 'fields.saved' : 'fields.added'} values={{ name: name.trim() }} />)
    },
  })
  const send = (values: Values) => {
    const names = lines.map(l => l.name.trim().toLowerCase())
    const fault = !hasOptions ? undefined : !lines.length ? 'fields.option.none' : names.includes('') || new Set(names).size < names.length ? 'fields.option.missing' : undefined
    setWrong(fault)
    return fault ? Promise.resolve() : save.mutateAsync(values)
  }
  return (
    <Form form={form} onSend={send} onCancel={onClose} action={<FormattedMessage id={field ? 'fields.save' : 'fields.add'} />}>
      <TextField label={formatMessage({ id: 'fields.name' })} autoComplete="off" {...fieldOf(form, 'name', formatMessage({ id: 'fields.name.missing' }))} />
      {!field && (
        <SelectField label={formatMessage({ id: 'fields.kind' })} help={formatMessage({ id: 'fields.kind.help' })} {...fieldOf(form, 'kind')}>
          {kinds.map(k => (
            <option key={k} value={k}>
              {formatMessage({ id: `fields.kind.${k}` })}
            </option>
          ))}
        </SelectField>
      )}
      {hasOptions && <Options lines={lines} onChange={setLines} wrong={wrong && formatMessage({ id: wrong })} isOld={!!field} />}
    </Form>
  )
}

function Options({ lines, onChange, wrong, isOld }: { lines: Line[]; onChange: (change: (old: Line[]) => Line[]) => void; wrong?: string; isOld: boolean }) {
  const { formatMessage } = useIntl()
  const id = useId()
  const last = useRef(lines.length)
  const added = useRef<number>(undefined)
  const add = () =>
    onChange(old => {
      added.current = ++last.current
      return [...old, { key: added.current, name: '', color: colours[(old.length + 1) % colours.length]! }]
    })
  const set = (key: number, change: Partial<Line>) => onChange(old => old.map(l => (l.key === key ? { ...l, ...change } : l)))
  return (
    <fieldset className="mt-2 min-w-0 border-0 p-0" aria-describedby={`${id}-below`}>
      <legend className="pb-[0.375rem] font-[500]">
        <FormattedMessage id="fields.options" />
      </legend>
      <ul className="grid gap-2">
        {lines.map(({ key, name, color }, at) => (
          <li key={key} className="flex min-w-0 items-center gap-2 max-medium:flex-wrap">
            <input
              ref={field => {
                if (added.current !== key || !field) return
                added.current = undefined
                field.focus()
              }}
              className={`${controlClass} min-w-0 max-medium:w-full medium:flex-1`}
              aria-label={formatMessage({ id: 'fields.option' }, { number: at + 1 })}
              autoComplete="off"
              maxLength={60}
              value={name}
              onChange={e => set(key, { name: e.target.value })}
            />
            <select className={`${controlClass} w-[6.5rem] max-medium:flex-1`} aria-label={formatMessage({ id: 'fields.option.colour' }, { number: at + 1 })} value={color} onChange={e => set(key, { color: e.target.value as Line['color'] })}>
              {colours.map(c => (
                <option key={c} value={c}>
                  {formatMessage({ id: `colour.${c}` })}
                </option>
              ))}
            </select>
            <IconButton icon="x" name={formatMessage({ id: 'fields.option.remove' }, { number: at + 1 })} onClick={() => onChange(old => old.filter(l => l.key !== key))} />
          </li>
        ))}
      </ul>
      <div id={`${id}-below`} aria-live="polite" className="py-1 *:p-0">
        {wrong ? (
          <Wrong>{wrong}</Wrong>
        ) : (
          isOld && (
            <p className="text-small text-muted">
              <FormattedMessage id="fields.options.help" />
            </p>
          )
        )}
      </div>
      {lines.length < mostOptions && (
        <Button icon="plus" onClick={add}>
          <FormattedMessage id="fields.option.add" />
        </Button>
      )}
    </fieldset>
  )
}
