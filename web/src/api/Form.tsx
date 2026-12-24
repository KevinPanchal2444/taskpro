import { useState, type ReactNode } from 'react'
import { useForm, type DefaultValues, type FieldValues, type Path, type UseFormReturn } from 'react-hook-form'
import { FormattedMessage } from 'react-intl'
import { Button } from '../ui/Button'
import { Wrong } from '../ui/fields'
import { Reason } from './Reason'
import { RequestFault } from './request'

/** A field is looked at when it is left, not while somebody types. */
export const useFields = <T extends FieldValues>(defaultValues: DefaultValues<T>) => useForm<T>({ mode: 'onBlur', defaultValues })

type Props<T extends FieldValues> = {
  form: UseFormReturn<T>
  onSend: (values: T) => Promise<unknown>
  /** The button that sends, for example "Create task". */
  action: ReactNode
  onCancel?: () => void
  children: ReactNode
}

/** Sends the fields once, shows below each what the server found wrong, and gives the first wrong one the focus. */
export function Form<T extends FieldValues>({ form, onSend, action, onCancel, children }: Props<T>) {
  const [fault, setFault] = useState<unknown>()
  const send = form.handleSubmit(async values => {
    setFault(undefined)
    try {
      await onSend(values)
    } catch (e) {
      if (!showWrongFields(form, e)) setFault(e)
    }
  })
  return (
    <form onSubmit={send} noValidate>
      {children}
      {/* Always there, because a screen reader reads out only what changes in an area that it knows. */}
      <div role="alert">
        {fault !== undefined && (
          <Wrong>
            <Reason fault={fault} changing />
          </Wrong>
        )}
      </div>
      <div className="ends">
        {onCancel && (
          <Button onClick={onCancel}>
            <FormattedMessage id="action.cancel" />
          </Button>
        )}
        <Button kind="main" type="submit" working={form.formState.isSubmitting}>
          {action}
        </Button>
      </div>
    </form>
  )
}

function showWrongFields<T extends FieldValues>(form: UseFormReturn<T>, fault: unknown) {
  if (!(fault instanceof RequestFault) || !fault.fields.length) return false
  const names = Object.keys(form.getValues())
  const wrong = fault.fields.toSorted((a, b) => names.indexOf(a.field) - names.indexOf(b.field))
  // A field that the form does not have cannot be marked. Then the whole answer is shown as a fault.
  if (wrong.some(w => !names.includes(w.field))) return false
  wrong.forEach((w, at) => form.setError(w.field as Path<T>, { message: w.message }, { shouldFocus: at === 0 }))
  return true
}
