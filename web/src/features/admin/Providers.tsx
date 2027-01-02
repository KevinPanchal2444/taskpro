import '../../i18n/admin'
import { useQueryClient, useSuspenseQuery } from '@tanstack/react-query'
import { useState } from 'react'
import { FormattedMessage, useIntl } from 'react-intl'
import { Area } from '../../api/Area'
import { ask } from '../../api/ask'
import type { ProviderItem } from '../../api/gen/types'
import { queries } from '../../api/queries'
import { Reason } from '../../api/Reason'
import { useChange } from '../../api/useChange'
import { useDialog } from '../../api/useDialog'
import { Empty } from '../../ui/Empty'
import { Icon } from '../../ui/Icon'
import { Menu, MenuItem, MenuLine } from '../../ui/Menu'
import { complain, say } from '../../ui/messages'
import { MarginPart } from '../../ui/small'
import { keepFocus } from '../../ui/useKeptFocus'
import { Head } from '../account'
import { HeadButton } from '../navigation'
import { nameClass, noteClass, rowButtonClass, rowClass, wordsClass } from '../projects'
import { SignInRules } from './SignInRules'

export function Providers() {
  const { formatMessage } = useIntl()
  const [open, setOpen] = useState<{ what: '' | 'edit' | 'try' | 'remove'; provider?: ProviderItem }>({ what: '' })
  const close = () => setOpen(old => ({ ...old, what: '' }))
  const edit = useDialog(() => import('./ProviderDialog').then(m => m.ProviderDialog))
  const trying = useDialog(() => import('./TryProvider').then(m => m.TryProvider))
  const remove = useDialog(() => import('./RemoveProvider').then(m => m.RemoveProvider))
  const begin = (what: 'edit' | 'try' | 'remove', provider?: ProviderItem) => {
    setOpen({ what, provider })
    void { edit, try: trying, remove }[what].load()
  }
  const { provider } = open
  return (
    <>
      <Head title={formatMessage({ id: 'admin.title.sign_in' })}>
        <HeadButton icon="plus" working={edit.isLoading && !provider} onClick={() => begin('edit')}>
          <FormattedMessage id="admin.provider.new" />
        </HeadButton>
      </Head>
      <Area failed={<FormattedMessage id="admin.providers.failed" />}>
        <List onPick={begin} />
      </Area>
      <Area failed={<FormattedMessage id="admin.settings.failed" />}>
        <SignInRules />
      </Area>
      {edit.show({ provider, open: open.what === 'edit', onClose: close })}
      {provider && trying.show({ provider, open: open.what === 'try', onClose: close })}
      {provider && remove.show({ provider, open: open.what === 'remove', onClose: close })}
    </>
  )
}

function List({ onPick }: { onPick: (what: 'edit' | 'try' | 'remove', provider: ProviderItem) => void }) {
  const { formatMessage } = useIntl()
  const client = useQueryClient()
  const { items } = useSuspenseQuery(queries.providers).data
  const change = useChange({
    mutationFn: ({ id, enabled }: ProviderItem) => ask('PATCH /admin/providers/{id}', { path: { id }, body: { enabled: !enabled } }),
    onSuccess: async (_, { id, name, enabled }) => {
      await client.invalidateQueries({ queryKey: queries.providers.queryKey })
      void client.invalidateQueries({ queryKey: queries.about.queryKey })
      keepFocus(`[data-provider-menu="${id}"]`)
      say(<FormattedMessage id={enabled ? 'admin.provider.is_off' : 'admin.provider.is_on'} values={{ name }} />)
    },
    onError: fault => complain(<Reason fault={fault} changing />),
  })
  return (
    <MarginPart margin={<FormattedMessage id="admin.providers" />}>
      {!items.length && (
        <li>
          <Empty text={<FormattedMessage id="admin.providers.none" />} />
        </li>
      )}
      {items.map(p => (
        <li key={p.id} className={rowClass}>
          <Icon name="lock-simple" className="text-muted" />
          <span className={wordsClass}>
            <span className={nameClass} title={p.name}>
              {p.name}
            </span>
            <span className={noteClass}>
              <FormattedMessage id={p.enabled ? 'admin.provider.on' : 'admin.provider.off'} values={{ people: p.people }} />
            </span>
          </span>
          <Menu
            name={p.name}
            align="end"
            trigger={
              <button type="button" className={rowButtonClass} aria-label={formatMessage({ id: 'admin.provider.menu' }, { name: p.name })} data-provider-menu={p.id}>
                <Icon name="dots-three" />
              </button>
            }
          >
            <MenuItem icon="check" onPick={() => onPick('try', p)}>
              <FormattedMessage id="admin.provider.try" />
            </MenuItem>
            <MenuItem icon="gear" onPick={() => onPick('edit', p)}>
              <FormattedMessage id="admin.provider.change" />
            </MenuItem>
            <MenuItem icon="lock-simple" onPick={() => change.mutate(p)}>
              <FormattedMessage id={p.enabled ? 'admin.provider.switch_off' : 'admin.provider.switch_on'} />
            </MenuItem>
            <MenuLine />
            <MenuItem icon="trash" onPick={() => onPick('remove', p)}>
              <FormattedMessage id="admin.provider.remove" />
            </MenuItem>
          </Menu>
        </li>
      ))}
    </MarginPart>
  )
}
