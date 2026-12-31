import { useEffect, useRef, useState, type FormEvent, type ReactNode } from 'react'
import { useForm, type DefaultValues, type FieldValues, type Path, type UseFormReturn } from 'react-hook-form'
import { FormattedMessage } from 'react-intl'
import { Button, endsClass } from '../ui/Button'
import { Wrong } from '../ui/fields'
import { complain } from '../ui/messages'
import { Reason } from './Reason'
import { RequestFault } from './request'

/** A field is looked at when it is left, not while somebody types. */
export const useFields = <T extends FieldValues>(defaultValues: DefaultValues<T>) => useForm<T>({ mode: 'onBlur', reValidateMode: 'onBlur', defaultValues })

const isSame = (a: unknown, b: unknown) => (typeof a === 'string' && typeof b === 'string' ? a.trim() === b.trim() : a === b)

/**
 * The fields of something that is there already and that others can change too. What somebody else changes appears where
 * nothing was typed. `typed` leaves out the other fields, so that saving does not write back what they had before.
 */
export function useSettings<T extends FieldValues>(now: T) {
  const form = useFields<T>(now as DefaultValues<T>)
  const known = useRef(now)
  const typed = (values: T) => Object.fromEntries(Object.entries(values).filter(([name, value]) => !isSame(value, known.current[name]))) as Partial<T>
  useEffect(() => {
    const untouched = (Object.keys(now) as Path<T>[]).filter(name => now[name] !== known.current[name] && !(name in typed(form.getValues())))
    known.current = now
    for (const name of untouched) form.setValue(name, now[name])
  })
  return { form, typed }
}

/** What the server refused in a form, by the name of the field. Leaving the field unchanged must not take it away. */
const refused = new WeakMap<object, Map<string, { value: unknown; message: string }>>()

/** What a field needs from its form. `rule` is what is said if it stays empty, or finds what is wrong with it. */
export const fieldOf = <T extends FieldValues>(form: UseFormReturn<T>, name: Path<T>, rule?: string | ((value: string) => string | undefined)) => ({
  ...form.register(name, {
    validate: value => {
      const old = refused.get(form.control)?.get(name)
      if (old && old.value === value) return old.message
      return typeof rule === 'function' ? rule(value) : !rule || !!String(value).trim() || rule
    },
    // With the first letter and not when the field is left: then the button would move away under the pointer.
    onChange: () => form.clearErrors(name),
  }),
  wrong: form.getFieldState(name, form.formState).error?.message,
})

type Props<T extends FieldValues> = {
  form: UseFormReturn<T>
  /** For a mutation take `useChange`, because the form tells its faults. */
  onSend: (values: T) => Promise<unknown>
  /** The button that sends, for example "Create task". */
  action: ReactNode
  /** `delete` for what destroys something. */
  kind?: 'main' | 'delete'
  onCancel?: () => void
  /** Instead of "Cancel", for example "Keep workspace". */
  cancel?: ReactNode
  children: ReactNode
}

/** Sends the fields once, shows below each what the server found wrong, and gives the first wrong one the focus. */
export function Form<T extends FieldValues>({ form, onSend, action, kind = 'main', onCancel, cancel = <FormattedMessage id="action.cancel" />, children }: Props<T>) {
  const [fault, setFault] = useState<ReactNode>()
  const element = useRef<HTMLFormElement>(null)
  const isSending = useRef(false)
  const isHere = useRef(false)
  useEffect(() => {
    isHere.current = true
    return () => void (isHere.current = false)
  }, [])

  const send = async (e: FormEvent) => {
    e.preventDefault()
    // The second press of a double click can come when the dialog is already fading out.
    if (isSending.current || element.current!.closest('[role=dialog][data-state=closed]')) return
    isSending.current = true
    setFault(undefined)
    refused.delete(form.control)
    form.clearErrors() // A fault of a name that is not registered would never go away, and the form could not be sent again.
    try {
      await form.handleSubmit(async values => {
        try {
          await onSend(values)
        } catch (e) {
          const reason = <Reason fault={e} changing />
          // Whoever left while it was on its way hears of it as a message.
          if (!isHere.current) return complain(reason)
          if (!(e instanceof RequestFault) || !e.fields.length) return setFault(reason)
          setFault(markFields(form, element.current!, e.fields))
        }
      })()
    } finally {
      isSending.current = false
    }
  }
  return (
    <form ref={element} onSubmit={send} noValidate>
      {children}
      {/* Always there, because a screen reader reads out only what changes in an area that it knows. */}
      <div role="alert" className="*:items-start *:px-0 *:pt-3 *:pb-0">{fault && <Wrong>{fault}</Wrong>}</div>
      <div className={endsClass}>
        {onCancel && (
          <Button onClick={onCancel}>{cancel}</Button>
        )}
        <Button kind={kind} type="submit" working={form.formState.isSubmitting}>
          {action}
        </Button>
      </div>
    </form>
  )
}

/** Marks the fields that somebody can see, and gives back what is said about the others. */
function markFields<T extends FieldValues>(form: UseFormReturn<T>, element: HTMLFormElement, fields: RequestFault['fields']) {
  const controls = [...element.elements] as HTMLInputElement[]
  const place = (name: string) => controls.findIndex(c => c.name === name && c.checkVisibility())
  const placed = fields.map(f => ({ ...f, at: place(f.field) })).sort((a, b) => a.at - b.at)
  const [marked, others] = [placed.filter(f => f.at >= 0), placed.filter(f => f.at < 0)]
  refused.set(form.control, new Map(marked.map(f => [f.field, { value: form.getValues(f.field as Path<T>), message: f.message }])))
  marked.forEach((f, i) => form.setError(f.field as Path<T>, { message: f.message }, { shouldFocus: i === 0 }))
  return others.map(f => f.message).join(' ')
}
