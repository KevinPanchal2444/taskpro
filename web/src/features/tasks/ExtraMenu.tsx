import '../../i18n/work'
import { cloneElement, useRef, useState, type ComponentProps, type ReactElement } from 'react'
import { FormattedMessage, useIntl } from 'react-intl'
import type { TaskItem, UsedField } from '../../api/gen/types'
import { fieldOf, Form, useFields } from '../../api/Form'
import { Dialog } from '../../ui/Dialog'
import { TextField } from '../../ui/fields'
import { ChoiceMenu, Menu, MenuTick, type Choice } from '../../ui/Menu'
import { SwatchLabel } from '../../ui/small'
import { extraName, extraValue } from './extra'
import { DayMenu, PersonMenu } from './FieldMenu'
import type { Change } from './useChangeTask'

type Props = { field: UsedField; task: TaskItem; workspace: string; onChange: Change; trigger: ReactElement; isOpenAtFirst?: boolean }

/** What the button of an extra field opens: a menu where one chooses, and a small dialog where one writes. */
export function ExtraMenu({ field, task, workspace, onChange, trigger, isOpenAtFirst }: Props) {
  const { formatMessage } = useIntl()
  const { kind, options, required } = field
  const id = extraName(field.id)
  const value = extraValue(task, id)
  const name = formatMessage({ id: 'task.field.of' }, { key: task.key, field: field.name })
  const pick = (now: unknown) => void onChange(task, id, now)
  const none: Choice<string | null>[] = required ? [] : [{ value: null, text: <FormattedMessage id="task.extra.none" /> }]
  const menu = { name, trigger, isOpenAtFirst }
  switch (kind) {
    case 'select':
      return (
        <ChoiceMenu<string | null>
          {...menu}
          choices={[...options.filter(o => !o.archived || o.id === value).map(o => ({ value: o.id, typed: o.name, text: <SwatchLabel name={o.name} colour={o.color} /> })), ...none]}
          chosen={value as string | null}
          onPick={pick}
        />
      )
    case 'multi_select': {
      const chosen = (value ?? []) as string[]
      return (
        <Menu {...menu}>
          {options
            .filter(o => !o.archived || chosen.includes(o.id))
            .map(o => (
              <MenuTick
                key={o.id}
                typed={o.name}
                isOn={chosen.includes(o.id)}
                onPick={isOn => {
                  const now = isOn ? [...chosen, o.id] : chosen.filter(id => id !== o.id)
                  if (now.length || !required) pick(now.length ? now : null)
                }}
              >
                <SwatchLabel name={o.name} colour={o.color} />
              </MenuTick>
            ))}
        </Menu>
      )
    }
    case 'checkbox':
      return (
        <ChoiceMenu<true | null>
          {...menu}
          choices={[
            { value: true, text: <FormattedMessage id="task.extra.yes" /> },
            { value: null, text: <FormattedMessage id="task.extra.no" /> },
          ]}
          chosen={value as true | null}
          onPick={pick}
        />
      )
    case 'person':
      return <PersonMenu {...menu} {...{ workspace, project: task.project_id }} chosen={value as string | null} onPick={pick} />
    case 'date':
      return <DayMenu {...menu} chosen={value as string | null} onPick={pick} />
  }
  return <Written {...{ field, value }} {...menu} onPick={pick} />
}

/** For a text, a number and an address. */
function Written({ field, name, trigger, isOpenAtFirst, value, onPick }: { field: UsedField; name: string; trigger: ReactElement; isOpenAtFirst?: boolean; value: unknown; onPick: (value: unknown) => void }) {
  const [isOpen, setOpen] = useState(!!isOpenAtFirst)
  const onClose = () => setOpen(false)
  const button = useRef<HTMLButtonElement>(null)
  return (
    <>
      {cloneElement(trigger as ReactElement<ComponentProps<'button'>>, { ref: button, 'aria-haspopup': 'dialog', 'aria-expanded': isOpen, onClick: () => setOpen(true) })}
      {/* The button that was pressed first is gone since this file was loaded. */}
      <Dialog title={name} open={isOpen} onClose={onClose} returnTo={() => button.current}>
        <Writing {...{ field, value, onPick, onClose }} />
      </Dialog>
    </>
  )
}

const digits = (text: string) => text.replace(/^-|\./g, '').replace(/^0+/, '').length

function Writing({ field: { name, kind, required }, value, onPick, onClose }: { field: UsedField; value: unknown; onPick: (value: unknown) => void; onClose: () => void }) {
  const { formatMessage } = useIntl()
  const form = useFields({ text: value === null ? '' : String(value) })
  const send = ({ text }: { text: string }) => {
    const now = text.trim()
    const wrong =
      !now && required
        ? 'task.extra.required'
        : now && kind === 'number' && (!/^-?\d*\.?\d+$/.test(now) || digits(now) > 15)
          ? 'task.extra.number'
          : now && kind === 'url' && !/^https?:\/\/[^\s/?#]+\S*$/i.test(now)
            ? 'task.extra.url'
            : undefined
    if (wrong) form.setError('text', { message: formatMessage({ id: wrong }) }, { shouldFocus: true })
    else {
      onClose()
      const next = !now ? null : kind === 'number' ? Number(now) : now
      if (next !== value) onPick(next)
    }
    return Promise.resolve()
  }
  return (
    <Form form={form} onSend={send} onCancel={onClose} action={<FormattedMessage id="task.extra.save" />}>
      <TextField
        label={name}
        autoComplete="off"
        maxLength={kind === 'url' ? 2000 : 1000}
        inputMode={kind === 'number' ? 'decimal' : kind === 'url' ? 'url' : undefined}
        {...fieldOf(form, 'text')}
      />
    </Form>
  )
}
