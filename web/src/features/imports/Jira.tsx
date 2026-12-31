import { useQueryClient, useSuspenseQuery } from '@tanstack/react-query'
import { useState } from 'react'
import { FormattedMessage, useIntl } from 'react-intl'
import { ask } from '../../api/ask'
import { fieldOf, Form, useFields } from '../../api/Form'
import type { ImportAnswerBody } from '../../api/gen/types'
import { queries } from '../../api/queries'
import { useChange } from '../../api/useChange'
import { Button } from '../../ui/Button'
import { PasswordField, TextField, TickBox } from '../../ui/fields'
import { formClass, MarginPart } from '../../ui/small'
import { Into } from './Settings'
import { useSettle } from './useSettle'

type Props = { workspace: string; data: ImportAnswerBody }

/** Whether the server knows what is in every project that was chosen. Until then it has to ask Jira first. */
export const isLookedAt = ({ source, options, mapping }: ImportAnswerBody) =>
  source !== 'jira' || (!!options.projects?.length && options.projects.every(key => mapping.projects?.some(p => p.from === key)))

/** The address and the token. The token is forgotten when an import has ended, and with another address. */
export function Connection({ workspace, data }: Props) {
  const { formatMessage } = useIntl()
  const client = useQueryClient()
  const [isOpen, setOpen] = useState(false)
  const { id, options, mapping, has_token } = data
  const path = { workspace_id: workspace, id }
  const form = useFields({ address: options.address ?? '', token: '' })
  const connect = useChange({
    mutationFn: async ({ address, token }: { address: string; token: string }) => {
      const now = await ask('PATCH /workspaces/{workspace_id}/imports/{id}', { path, body: { options: { ...options, address }, mapping, token } })
      if (!isLookedAt(now)) await ask('POST /workspaces/{workspace_id}/imports/{id}/check', { path })
    },
    onSuccess: async () => {
      form.reset({ address: form.getValues('address'), token: '' })
      setOpen(false)
      await client.invalidateQueries({ queryKey: queries.imports(workspace).queryKey })
    },
  })
  return (
    <MarginPart margin={<FormattedMessage id="import.jira" />} as="div">
      <div className={formClass}>
        {has_token && !isOpen ? (
          <div className="grid justify-items-start gap-3 pt-3">
            <p className="max-w-full wrap-anywhere">{options.address}</p>
            <Button onClick={() => setOpen(true)}>
              <FormattedMessage id="import.jira.other" />
            </Button>
          </div>
        ) : (
          <Form form={form} onSend={values => connect.mutateAsync(values)} action={<FormattedMessage id="import.jira.connect" />}>
            <TextField
              label={formatMessage({ id: 'import.jira.address' })}
              help={formatMessage({ id: 'import.jira.address.help' })}
              inputMode="url"
              autoComplete="off"
              spellCheck={false}
              {...fieldOf(form, 'address', formatMessage({ id: 'import.jira.address.missing' }))}
            />
            <PasswordField
              label={formatMessage({ id: 'import.jira.token' })}
              help={formatMessage({ id: 'import.jira.token.help' })}
              autoComplete="new-password"
              {...fieldOf(form, 'token', formatMessage({ id: 'import.jira.token.missing' }))}
            />
          </Form>
        )}
      </div>
    </MarginPart>
  )
}

/** Which projects come over. What is in the new ones, Jira is asked with the button. */
export function ChooseProjects({ workspace, data }: Props) {
  const client = useQueryClient()
  const settle = useSettle(workspace, data.id)
  const chosen = data.options.projects ?? []
  const look = useChange({
    mutationFn: () => ask('POST /workspaces/{workspace_id}/imports/{id}/check', { path: { workspace_id: workspace, id: data.id } }),
    onSettled: () => client.invalidateQueries({ queryKey: queries.imports(workspace).queryKey }),
  })
  if (!data.found.projects?.length) return null
  const isJira = data.source === 'jira'
  const most = 200 // as in the server
  return (
    <MarginPart margin={<FormattedMessage id={isJira ? 'import.jira.projects' : 'import.export.projects'} />} as="div">
      <div className={formClass}>
        {data.found.projects.map(p => (
          <TickBox
            key={p.key}
            label={`${p.name} (${p.key})`}
            checked={chosen.includes(p.key)}
            disabled={chosen.includes(p.key) ? !isJira && chosen.length === 1 : chosen.length >= most} // of an export at least one comes over
            onChange={e => {
              const isOn = e.target.checked
              settle(now => ({ options: { ...now.options, projects: [...(now.options.projects ?? []).filter(k => k !== p.key), ...(isOn ? [p.key] : [])] } }))
            }}
          />
        ))}
        {data.found.projects.length > most && (
          <p className="pt-3 text-muted">
            <FormattedMessage id="import.export.most" />
          </p>
        )}
        {!!chosen.length && !isLookedAt(data) && data.has_token && (
          <div className="pt-4">
            <Button kind="main" working={look.isPending} onClick={() => look.mutate()}>
              <FormattedMessage id="import.jira.look" />
            </Button>
          </div>
        )}
      </div>
    </MarginPart>
  )
}

export function IntoFields({ workspace, data: { id, options } }: Props) {
  const { formatMessage } = useIntl()
  const settle = useSettle(workspace, id)
  const { data: fields } = useSuspenseQuery(queries.fields(workspace))
  if (!options.fields?.length) return null
  return (
    <MarginPart margin={<FormattedMessage id="import.fields" />}>
      {options.fields.map(f => (
        <Into
          key={f.id}
          name={f.name}
          value={f.as}
          onChange={as => settle(now => ({ options: { ...now.options, fields: now.options.fields?.map(is => (is.id === f.id ? { ...is, as } : is)) } }))}
        >
          <option value="">{formatMessage({ id: 'import.column.none' })}</option>
          <option value="new">{formatMessage({ id: 'import.column.new' })}</option>
          {fields
            .filter(is => !is.archived_at)
            .map(is => (
              <option key={is.id} value={`field:${is.id}`}>
                {is.name}
              </option>
            ))}
        </Into>
      ))}
    </MarginPart>
  )
}

/** What of an export does not come over. */
export const NotInExport = () => (
  <MarginPart margin={<FormattedMessage id="import.not_taken" />} as="div">
    <p className="max-w-[40rem] px-2 pt-3 pb-3 max-medium:px-4">
      <FormattedMessage id="import.export.not_taken" />
    </p>
  </MarginPart>
)

/** What of Jira has no place here. It is said before anything starts. */
export function NotTaken({ data }: { data: ImportAnswerBody }) {
  const known = ['history', 'sprints', 'worklogs', 'permissions', 'workflows', 'boards'] as const
  const all = data.found.not_taken ?? []
  return (
    <MarginPart margin={<FormattedMessage id="import.not_taken" />} as="div">
      <ul className="grid max-w-[40rem] list-disc gap-1 ps-6 pt-3 pb-3">
        {known
          .filter(name => all.some(n => n.what === name))
          .map(name => (
            <li key={name}>
              <FormattedMessage id={`import.not_taken.${name}`} />
            </li>
          ))}
        {all
          .filter(n => n.what === 'field')
          .map(n => (
            <li key={n.name} className="wrap-anywhere">
              <FormattedMessage id="import.not_taken.field" values={{ name: n.name, count: n.count }} />
            </li>
          ))}
      </ul>
    </MarginPart>
  )
}
