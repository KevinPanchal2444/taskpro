import { useQueryClient, useSuspenseQuery } from '@tanstack/react-query'
import { FormattedMessage, useIntl } from 'react-intl'
import { ask } from '../../api/ask'
import { fieldOf, Form, useSettings } from '../../api/Form'
import type { ProviderItem } from '../../api/gen/types'
import { queries } from '../../api/queries'
import { useChange } from '../../api/useChange'
import { IconButton } from '../../ui/Button'
import { Dialog } from '../../ui/Dialog'
import { PasswordField, SelectField, TextField, TickBox } from '../../ui/fields'
import { complain, say } from '../../ui/messages'

type Props = { provider?: ProviderItem; open: boolean; onClose: () => void }

/** For a new provider, and for one that is there already. */
export function ProviderDialog({ provider, open, onClose }: Props) {
  const back = () => document.querySelector<HTMLElement>(`[data-provider-menu="${provider?.id}"]`)
  return (
    <Dialog wide title={<FormattedMessage id={provider ? 'admin.provider.change' : 'admin.provider.new'} />} open={open} onClose={onClose} returnTo={back}>
      <div className="px-2">
        <Fields provider={provider} onClose={onClose} />
      </div>
    </Dialog>
  )
}

type Values = {
  name: string
  issuer: string
  client_id: string
  client_secret: string
  email_domains: string
  vouches_for_addresses: boolean
  creates_accounts: boolean
  default_workspace_id: string
}

const split = (domains: string) => domains.split(/[\s,;]+/).filter(Boolean)

function Fields({ provider: p, onClose }: Omit<Props, 'open'>) {
  const { formatMessage } = useIntl()
  const client = useQueryClient()
  const { return_address } = useSuspenseQuery(queries.providers).data
  const { workspaces } = useSuspenseQuery(queries.me).data
  const { form, typed } = useSettings<Values>({
    name: p?.name ?? '',
    issuer: p?.issuer ?? '',
    client_id: p?.client_id ?? '',
    client_secret: '',
    email_domains: p?.email_domains.join(', ') ?? '',
    vouches_for_addresses: p?.vouches_for_addresses ?? false,
    creates_accounts: p?.creates_accounts ?? false,
    default_workspace_id: p?.default_workspace_id ?? '',
  })
  const save = useChange({
    gcTime: 0, // the secret must not stay in memory
    mutationFn: async (values: Values) => {
      if (p) {
        // The address and the client id cannot change.
        const { name, client_secret, vouches_for_addresses, creates_accounts, email_domains, default_workspace_id } = typed(values)
        const body = {
          ...{ name, client_secret, vouches_for_addresses, creates_accounts },
          ...(email_domains !== undefined && { email_domains: split(email_domains) }),
          ...(default_workspace_id !== undefined && { default_workspace_id: default_workspace_id || null }),
        }
        await ask('PATCH /admin/providers/{id}', { path: { id: p.id }, body })
      } else {
        const { email_domains, default_workspace_id, ...rest } = values
        // It is switched on after it was tried.
        await ask('POST /admin/providers', { body: { ...rest, email_domains: split(email_domains), default_workspace_id: default_workspace_id || null, enabled: false } })
      }
    },
    onSuccess: async (_, { name }) => {
      await client.invalidateQueries({ queryKey: queries.providers.queryKey })
      void client.invalidateQueries({ queryKey: queries.about.queryKey })
      onClose()
      say(<FormattedMessage id={p ? 'admin.provider.saved' : 'admin.provider.added'} values={{ name: name.trim() }} />)
    },
  })
  const copy = () =>
    navigator.clipboard.writeText(return_address).then(
      () => say(<FormattedMessage id="admin.provider.return.copied" />),
      () => complain(<FormattedMessage id="admin.provider.return.not_copied" />),
    )
  const needed = formatMessage({ id: 'admin.provider.needed' })
  // One that somebody else has chosen stays a choice, although this person may not know its name.
  const rooms = workspaces.filter(w => w.role === 'owner' || w.role === 'admin')
  const isStrange = !!p?.default_workspace_id && !rooms.some(w => w.id === p.default_workspace_id)
  return (
    <Form form={form} onSend={save.mutateAsync} onCancel={onClose} action={<FormattedMessage id={p ? 'admin.provider.save' : 'admin.provider.add'} />}>
      <div className="grid grid-cols-[minmax(0,1fr)_auto] items-center gap-2">
        <TextField
          label={formatMessage({ id: 'admin.provider.return' })}
          help={formatMessage({ id: 'admin.provider.return.help' })}
          readOnly
          value={return_address}
          onFocus={e => {
            e.target.select()
            e.target.scrollIntoView({ block: 'nearest' }) // WebKit does not do it by itself any more once the text is marked
          }}
        />
        <IconButton icon="link-simple" name={formatMessage({ id: 'admin.provider.return.copy' })} onClick={copy} />
      </div>
      <TextField
        label={formatMessage({ id: 'admin.provider.name' })}
        help={formatMessage({ id: 'admin.provider.name.help' })}
        autoComplete="off"
        maxLength={60}
        {...fieldOf(form, 'name', needed)}
      />
      <TextField
        label={formatMessage({ id: 'admin.provider.issuer' })}
        help={formatMessage({ id: p ? 'admin.provider.fixed' : 'admin.provider.issuer.help' })}
        autoComplete="off"
        inputMode="url"
        readOnly={!!p}
        {...fieldOf(form, 'issuer', needed)}
      />
      <TextField label={formatMessage({ id: 'admin.provider.client_id' })} autoComplete="off" readOnly={!!p} {...fieldOf(form, 'client_id', needed)} />
      <PasswordField
        label={formatMessage({ id: 'admin.provider.client_secret' })}
        help={p && formatMessage({ id: 'admin.provider.client_secret.kept' })}
        autoComplete="new-password"
        {...fieldOf(form, 'client_secret', p ? undefined : needed)}
      />
      <TextField
        label={formatMessage({ id: 'admin.provider.domains' })}
        help={formatMessage({ id: 'admin.provider.domains.help' })}
        autoComplete="off"
        {...fieldOf(form, 'email_domains')}
      />
      <TickBox
        label={<FormattedMessage id="admin.provider.vouches" />}
        help={<FormattedMessage id="admin.provider.vouches.help" />}
        {...fieldOf(form, 'vouches_for_addresses')}
      />
      <TickBox
        label={<FormattedMessage id="admin.provider.creates" />}
        help={<FormattedMessage id="admin.provider.creates.help" />}
        {...fieldOf(form, 'creates_accounts')}
      />
      <SelectField
        label={formatMessage({ id: 'admin.provider.workspace' })}
        help={formatMessage({ id: 'admin.provider.workspace.help' })}
        {...fieldOf(form, 'default_workspace_id')}
      >
        <option value="">{formatMessage({ id: 'admin.provider.workspace.none' })}</option>
        {isStrange && <option value={p.default_workspace_id!}>{formatMessage({ id: 'admin.provider.workspace.strange' })}</option>}
        {rooms.map(w => (
          <option key={w.id} value={w.id}>
            {w.name}
          </option>
        ))}
      </SelectField>
    </Form>
  )
}
