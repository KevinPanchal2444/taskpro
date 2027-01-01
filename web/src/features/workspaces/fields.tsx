import '../../i18n/settings'
import { useState } from 'react'
import type { FieldValues, Path, PathValue, UseFormReturn } from 'react-hook-form'
import { useIntl } from 'react-intl'
import { fieldOf } from '../../api/Form'
import { TextField } from '../../ui/fields'
import { suggestSlug } from './suggestSlug'

type Props<T extends FieldValues> = { form: UseFormReturn<T>; name: Path<T>; slug: Path<T>; isNew?: boolean }

/** Name and address part. For a new workspace the address part follows the name until somebody writes their own. */
export function WorkspaceFields<T extends FieldValues>({ form, name, slug, isNew }: Props<T>) {
  const { formatMessage } = useIntl()
  const [suggested, setSuggested] = useState('')
  const forName = fieldOf(form, name, formatMessage({ id: 'workspace.name.missing' }))
  const follow = (typed: string) => {
    if (!isNew || form.getValues(slug) !== suggested) return
    const next = suggestSlug(typed)
    setSuggested(next)
    form.setValue(slug, next as PathValue<T, Path<T>>)
  }
  return (
    <>
      <TextField
        label={formatMessage({ id: 'workspace.name' })}
        autoComplete="organization"
        {...forName}
        onChange={e => {
          void forName.onChange(e)
          follow(e.target.value)
        }}
      />
      <TextField
        label={formatMessage({ id: 'workspace.slug' })}
        help={formatMessage({ id: isNew ? 'workspace.slug.help' : 'workspace.slug.change' }, { address: `${location.host}/w/` })}
        autoCapitalize="none"
        spellCheck={false}
        {...fieldOf(form, slug, formatMessage({ id: 'workspace.slug.missing' }))}
      />
    </>
  )
}
