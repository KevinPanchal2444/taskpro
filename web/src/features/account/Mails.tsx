import '../../i18n/account'
import { useQueryClient, useSuspenseQuery } from '@tanstack/react-query'
import { FormattedMessage, useIntl } from 'react-intl'
import { Area } from '../../api/Area'
import { ask } from '../../api/ask'
import { fieldOf, Form, useSettings } from '../../api/Form'
import type { MailSettings, ProfileWorkspace } from '../../api/gen/types'
import { queries } from '../../api/queries'
import { useChange } from '../../api/useChange'
import { Empty } from '../../ui/Empty'
import { TickBox } from '../../ui/fields'
import { say } from '../../ui/messages'
import { formClass, MarginPart } from '../../ui/small'
import { Head } from './Frame'

const kinds = ['mentioned', 'assigned', 'commented', 'status_changed', 'reminders', 'added_to_project'] as const

/** What comes by mail, for each workspace by itself. Every mail about news has a link to this page. */
export function Mails() {
  const { formatMessage } = useIntl()
  const { workspaces } = useSuspenseQuery(queries.me).data
  return (
    <>
      <Head title={formatMessage({ id: 'account.notifications' })} />
      <MarginPart margin={null} as="div">
        {workspaces.length ? (
          <p className="max-w-(--reading-width) px-2 max-medium:px-4">
            <FormattedMessage id="mails.about" />
          </p>
        ) : (
          <Empty text={<FormattedMessage id="mails.none" />} />
        )}
      </MarginPart>
      {workspaces.map(w => (
        <MarginPart key={w.id} margin={<span className="wrap-anywhere">{w.name}</span>} as="div">
          <Area failed={<FormattedMessage id="mails.failed" />}>
            <Settings workspace={w} />
          </Area>
        </MarginPart>
      ))}
    </>
  )
}

function Settings({ workspace: { id, name } }: { workspace: ProfileWorkspace }) {
  const { formatMessage } = useIntl()
  const client = useQueryClient()
  const { data } = useSuspenseQuery(queries.mailSettings(id))
  const { form } = useSettings(data)
  const save = useChange({
    mutationFn: (mail: MailSettings) => ask('PUT /workspaces/{workspace_id}/notification-settings', { path: { workspace_id: id }, body: { mail } }),
    onSuccess: (_, mail) => {
      client.setQueryData(queries.mailSettings(id).queryKey, mail)
      say(<FormattedMessage id="mails.saved" values={{ name }} />)
    },
  })
  return (
    <div className={formClass} role="group" aria-label={formatMessage({ id: 'mails.of' }, { name })}>
      <Form form={form} onSend={save.mutateAsync} action={<FormattedMessage id="mails.save" />}>
        {kinds.map(kind => (
          <TickBox key={kind} label={<FormattedMessage id={`mails.${kind}`} />} {...fieldOf(form, kind)} />
        ))}
      </Form>
    </div>
  )
}
