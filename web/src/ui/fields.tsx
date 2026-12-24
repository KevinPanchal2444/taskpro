import { useId, useState, type ComponentProps, type ReactNode } from 'react'
import { FormattedMessage } from 'react-intl'
import { Icon } from './Icon'

type FieldProps = {
  label: ReactNode
  /** What one should know before the mistake is made. */
  help?: ReactNode
  /** What is wrong and what to do. */
  wrong?: ReactNode
}

export const Wrong = ({ children }: { children: ReactNode }) => (
  <p className="wrong">
    <Icon name="warning" />
    <span>{children}</span>
  </p>
)

/** Label above, the control, and one line below that is always there, so that nothing jumps away under the pointer. */
function Field({ label, help, wrong, id, above, children }: FieldProps & { id: string; above?: ReactNode; children: ReactNode }) {
  return (
    <div className="field">
      <label htmlFor={id}>{label}</label>
      {above}
      {children}
      <div className="below" id={`${id}-below`} aria-live="polite">
        {wrong ? <Wrong>{wrong}</Wrong> : help && <p className="help">{help}</p>}
      </div>
    </div>
  )
}

const describe = (id: string, wrong: ReactNode) => ({ id, 'aria-invalid': !!wrong || undefined, 'aria-describedby': `${id}-below` })

export function TextField({ label, help, wrong, suggestions, ...rest }: FieldProps & ComponentProps<'input'> & { suggestions?: string[] }) {
  const id = useId()
  return (
    <Field {...{ label, help, wrong, id }}>
      <input list={suggestions && `${id}-list`} {...describe(id, wrong)} {...rest} />
      {suggestions && (
        <datalist id={`${id}-list`}>
          {suggestions.map(s => (
            <option key={s} value={s} />
          ))}
        </datalist>
      )}
    </Field>
  )
}

export function TextArea({ label, help, wrong, ...rest }: FieldProps & ComponentProps<'textarea'>) {
  const id = useId()
  return (
    <Field {...{ label, help, wrong, id }}>
      <textarea {...describe(id, wrong)} {...rest} />
    </Field>
  )
}

/** For up to seven entries. */
export function SelectField({ label, help, wrong, children, ...rest }: FieldProps & ComponentProps<'select'>) {
  const id = useId()
  return (
    <Field {...{ label, help, wrong, id }}>
      <select {...describe(id, wrong)} {...rest}>
        {children}
      </select>
    </Field>
  )
}

/** The rule stands above the field. Pasting and password managers work; `autoComplete` tells them which password is meant. */
export function PasswordField({
  label,
  help,
  wrong,
  ...rest
}: FieldProps & ComponentProps<'input'> & { autoComplete: 'current-password' | 'new-password' }) {
  const id = useId()
  const [shown, setShown] = useState(false)
  const rule = help && (
    <p className="help" id={`${id}-rule`}>
      {help}
    </p>
  )
  return (
    <Field {...{ label, wrong, id }} above={rule}>
      <div className="password">
        <input type={shown ? 'text' : 'password'} spellCheck={false} autoCapitalize="none" {...describe(id, wrong)} aria-describedby={`${id}-rule ${id}-below`} {...rest} />
        <button type="button" onClick={() => setShown(!shown)}>
          <FormattedMessage id={shown ? 'password.hide' : 'password.show'} />
        </button>
      </div>
    </Field>
  )
}

export function TickBox({ label, help, ...rest }: Omit<FieldProps, 'wrong'> & ComponentProps<'input'>) {
  const id = useId()
  return (
    <div className="tick-box">
      <input type="checkbox" id={id} aria-describedby={help ? `${id}-help` : undefined} {...rest} />
      <label htmlFor={id}>{label}</label>
      {help && (
        <p className="help" id={`${id}-help`}>
          {help}
        </p>
      )}
    </div>
  )
}

/** One of a few, each with a sentence that explains it. `rest` goes to every entry, for example what `register` returns. */
export function Choices({
  label,
  choices,
  chosen,
  ...rest
}: {
  label: ReactNode
  choices: { value: string; name: ReactNode; help: ReactNode }[]
  /** The entry that is chosen at first. */
  chosen?: string
} & Omit<ComponentProps<'input'>, 'value' | 'defaultValue'>) {
  const id = useId()
  return (
    <fieldset className="field roles">
      <legend>{label}</legend>
      {choices.map(c => (
        <label key={c.value}>
          <input type="radio" value={c.value} aria-labelledby={`${id}-${c.value}`} aria-describedby={`${id}-${c.value}-help`} defaultChecked={c.value === chosen} {...rest} />
          <strong id={`${id}-${c.value}`}>{c.name}</strong>
          <small id={`${id}-${c.value}-help`}>{c.help}</small>
        </label>
      ))}
    </fieldset>
  )
}
