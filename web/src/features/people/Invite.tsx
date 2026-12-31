import '../../i18n/people'
import { useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { FormattedMessage, useIntl } from 'react-intl'
import { ask } from '../../api/ask'
import { fieldOf, Form, useFields } from '../../api/Form'
import { queries } from '../../api/queries'
import { useChange } from '../../api/useChange'
import type { InvitedItem, ProjectBody, ProjectPersonItem } from '../../api/gen/types'
import { Button, endsClass } from '../../ui/Button'
import { Dialog } from '../../ui/Dialog'
import { Choices, SelectField, TextArea } from '../../ui/fields'
import { say } from '../../ui/messages'
import { readAddresses } from './addresses'
import { LinkToCopy } from './LinkToCopy'

const most = 50 // The server takes no more at once.

const projectRoles = ['contributor', 'commenter', 'viewer', 'manager'] as const

type Props = {
  workspaceId: string
  /** With one, a guest is invited, who sees only this project. */
  project?: ProjectBody
  open: boolean
  onClose: () => void
}
type Values = { emails: string; role: 'admin' | 'member'; project_role: ProjectPersonItem['role'] }

export function Invite({ workspaceId, project, open, onClose }: Props) {
  const { formatMessage } = useIntl()
  const client = useQueryClient()
  const [results, setResults] = useState<InvitedItem[]>()
  const form = useFields<Values>({ emails: '', role: 'member', project_role: 'contributor' })
  const invite = useChange({
    mutationFn: ({ emails, role, project_role }: Values) =>
      ask('POST /workspaces/{workspace_id}/invitations', {
        path: { workspace_id: workspaceId },
        body: { emails: readAddresses(emails).good, ...(project ? { role: 'guest', project_id: project.id, project_role } : { role }) },
      }),
    onSuccess: ({ items }) => {
      void client.invalidateQueries({ queryKey: queries.invitations(workspaceId).queryKey })
      form.reset()
      if (items.some(i => i.result !== 'sent' || i.invitation?.link)) return setResults(items)
      onClose()
      say(<FormattedMessage id="invite.sent" values={{ count: items.length, address: items[0]?.email }} />)
    },
  })
  const problem = (text: string) => {
    const { good, wrong } = readAddresses(text)
    if (wrong.length) return formatMessage({ id: 'invite.wrong' }, { addresses: wrong.join(', ') })
    if (!good.length) return formatMessage({ id: 'invite.missing' })
    return good.length > most ? formatMessage({ id: 'invite.too_many' }, { count: good.length, most }) : undefined
  }
  const close = () => {
    onClose()
    setResults(undefined)
  }
  return (
    <Dialog title={<FormattedMessage id={results ? 'invite.results' : project ? 'project.invite' : 'invite.title'} />} open={open} onClose={close}>
      {results ? (
        <Results items={results} onClose={close} />
      ) : (
        <Form form={form} onSend={invite.mutateAsync} onCancel={close} action={<FormattedMessage id="invite.action" />}>
          <TextArea label={formatMessage({ id: 'invite.addresses' })} help={formatMessage({ id: 'invite.addresses.help' })} {...fieldOf(form, 'emails', problem)} />
          {project ? (
            <SelectField
              label={formatMessage({ id: 'invite.project_role' }, { name: project.name })}
              help={formatMessage({ id: 'invite.project_role.help' })}
              {...fieldOf(form, 'project_role')}
            >
              {projectRoles.map(role => (
                <option key={role} value={role}>
                  {formatMessage({ id: `role.${role}` })}
                </option>
              ))}
            </SelectField>
          ) : (
            <Choices
              label={formatMessage({ id: 'field.role' })}
              choices={(['admin', 'member'] as const).map(role => ({
                value: role,
                name: formatMessage({ id: `role.${role}` }),
                help: formatMessage({ id: `role.${role}.may` }),
              }))}
              {...fieldOf(form, 'role')}
            />
          )}
        </Form>
      )}
    </Dialog>
  )
}

function Results({ items, onClose }: { items: InvitedItem[]; onClose: () => void }) {
  return (
    <>
      <ul className="mt-2">
        {items.map(i => (
          <li key={i.email} className="pt-2">
            {i.invitation?.link ? (
              <LinkToCopy address={i.email} link={i.invitation.link} />
            ) : (
              <FormattedMessage id={`invite.result.${i.result}`} values={{ address: <strong>{i.email}</strong> }} />
            )}
          </li>
        ))}
      </ul>
      <div className={endsClass}>
        <Button kind="main" onClick={onClose}>
          <FormattedMessage id="action.close" />
        </Button>
      </div>
    </>
  )
}
