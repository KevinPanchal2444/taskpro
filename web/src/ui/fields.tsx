import { useId, useState, type ComponentProps, type ReactNode } from 'react'
import { FormattedMessage } from 'react-intl'
import { Icon } from './Icon'

export const wrongClass = 'flex items-center gap-[0.375rem] px-2 pb-3 text-danger'
export const fieldClass = 'mt-4 grid grid-cols-[minmax(0,1fr)] gap-[0.375rem] font-[500]'
// Where a system has its own colours it draws no shadows, so there the edge is a border.
export const controlClass =
  'min-h-control-form rounded-control border-0 bg-sheet px-3 font-[400] inset-ring inset-ring-line-strong aria-invalid:inset-ring-danger forced-colors:border'
const helpClass = 'text-small text-muted'

type FieldProps = {
  label: ReactNode
  /** What one should know before the mistake is made. */
  help?: ReactNode
  /** What is wrong and what to do. */
  wrong?: ReactNode
}

export const Wrong = ({ children }: { children: ReactNode }) => (
  <p className={wrongClass}>
    <Icon name="warning" />
    <span className="min-w-0 wrap-anywhere">{children}</span>
  </p>
)

/** Label above, the control, and one line below that is always there, so that nothing jumps away under the pointer. */
function Field({ label, help, wrong, id, above, children }: FieldProps & { id: string; above?: ReactNode; children: ReactNode }) {
  return (
    <div className={fieldClass}>
      <label htmlFor={id}>{label}</label>
      {above}
      {children}
      <div className="min-h-[var(--line-small)] font-[400] *:items-start *:p-0" id={`${id}-below`} aria-live="polite">
        {wrong ? <Wrong>{wrong}</Wrong> : help && <p className={helpClass}>{help}</p>}
      </div>
    </div>
  )
}

const describe = (id: string, wrong: ReactNode) => ({ id, 'aria-invalid': !!wrong || undefined, 'aria-describedby': `${id}-below` })

export function TextField({ label, help, wrong, suggestions, ...rest }: FieldProps & ComponentProps<'input'> & { suggestions?: string[] }) {
  const id = useId()
  return (
    <Field {...{ label, help, wrong, id }}>
      <input className={controlClass} list={suggestions && `${id}-list`} {...describe(id, wrong)} {...rest} />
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
      <textarea
        className="min-h-[6rem] resize-y rounded-control border-0 bg-sheet px-3 py-2 font-[400] inset-ring inset-ring-line-strong aria-invalid:inset-ring-danger forced-colors:border"
        {...describe(id, wrong)}
        {...rest}
      />
    </Field>
  )
}

/** For up to seven entries. */
export function SelectField({ label, help, wrong, children, ...rest }: FieldProps & ComponentProps<'select'>) {
  const id = useId()
  return (
    <Field {...{ label, help, wrong, id }}>
      <select className={controlClass} {...describe(id, wrong)} {...rest}>
        {children}
      </select>
    </Field>
  )
}

/** The rule stands above the field. Pasting and password managers work; `autoComplete` tells them which password is meant. */
export function PasswordField({ label, help, wrong, ...rest }: FieldProps & ComponentProps<'input'> & { autoComplete: 'current-password' | 'new-password' }) {
  const id = useId()
  const [shown, setShown] = useState(false)
  const rule = help && (
    <p className="text-small font-[400] text-muted" id={`${id}-rule`}>
      {help}
    </p>
  )
  return (
    <Field {...{ label, wrong, id }} above={rule}>
      <div className="grid grid-cols-[minmax(0,1fr)] items-center *:[grid-area:1/1]">
        <input
          className="min-h-control-form rounded-control border-0 bg-sheet ps-3 pe-[5rem] font-[400] inset-ring inset-ring-line-strong aria-invalid:inset-ring-danger forced-colors:border"
          type={shown ? 'text' : 'password'}
          spellCheck={false}
          autoCapitalize="none"
          {...describe(id, wrong)}
          aria-describedby={`${id}-rule ${id}-below`}
          {...rest}
        />
        <button
          type="button"
          className="me-1 min-h-control-list justify-self-end rounded-[6px] px-2 font-[500] text-link hover:bg-hover"
          onClick={() => setShown(!shown)}
        >
          <FormattedMessage id={shown ? 'password.hide' : 'password.show'} />
        </button>
      </div>
    </Field>
  )
}

export function TickBox({ label, help, wrong, ...rest }: FieldProps & ComponentProps<'input'>) {
  const id = useId()
  return (
    <div className="mt-3 grid min-h-control-list grid-rows-[1fr] grid-cols-[1.125rem_minmax(0,1fr)] items-center gap-x-3 gap-y-0">
      <input
        type="checkbox"
        className="m-0 size-[1.125rem]"
        id={id}
        aria-invalid={!!wrong || undefined}
        aria-describedby={`${id}-help ${id}-wrong`}
        {...rest}
      />
      <label htmlFor={id}>{label}</label>
      {help && (
        <p className="col-2 text-small text-muted" id={`${id}-help`}>
          {help}
        </p>
      )}
      <div className="col-2 *:items-start *:p-0" id={`${id}-wrong`} aria-live="polite">
        {wrong && <Wrong>{wrong}</Wrong>}
      </div>
    </div>
  )
}

/** One of a few, each with a sentence that explains it. `rest` goes to every entry, for example what `register` returns. */
export function Choices({
  label,
  choices,
  chosen,
  wrong,
  ...rest
}: {
  label: ReactNode
  choices: { value: string; name: ReactNode; help: ReactNode }[]
  /** The entry that is chosen at first. */
  chosen?: string
  wrong?: ReactNode
} & Omit<ComponentProps<'input'>, 'value' | 'defaultValue'>) {
  const id = useId()
  return (
    <fieldset className="-mx-2 mt-4 -mb-[2px] grid min-w-0 gap-[2px] border-0 p-0 font-[400]">
      <legend className="px-2 pb-[0.375rem] font-[500]">{label}</legend>
      {choices.map(c => (
        <label
          key={c.value}
          className="grid grid-cols-[1.125rem_minmax(0,1fr)] gap-x-3 gap-y-0 rounded-control p-2 [transition:background_var(--time-quick)] hover:bg-hover has-checked:bg-selected"
        >
          <input
            type="radio"
            className="m-0 mt-px size-[1.125rem] appearance-none row-span-2 rounded-full border-0 bg-sheet p-0 font-[400] inset-ring-[1.75px] inset-ring-line-strong transition-[box-shadow] duration-quick checked:inset-ring-[5.5px] checked:inset-ring-action forced-colors:appearance-auto"
            value={c.value}
            aria-labelledby={`${id}-${c.value}`}
            aria-describedby={`${id}-${c.value}-help ${id}-wrong`}
            defaultChecked={c.value === chosen}
            {...rest}
          />
          <strong className="font-[500]" id={`${id}-${c.value}`}>
            {c.name}
          </strong>
          <small className="text-small font-[400] text-muted" id={`${id}-${c.value}-help`}>
            {c.help}
          </small>
        </label>
      ))}
      <div className="*:pt-1 *:pb-0" id={`${id}-wrong`} aria-live="polite">
        {wrong && <Wrong>{wrong}</Wrong>}
      </div>
    </fieldset>
  )
}
