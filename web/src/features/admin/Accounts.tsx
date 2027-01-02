import { useQueryClient, useSuspenseInfiniteQuery, useSuspenseQuery } from '@tanstack/react-query'
import { useNavigate, useSearch } from '@tanstack/react-router'
import { useDeferredValue, useState } from 'react'
import { FormattedList, FormattedMessage, useIntl } from 'react-intl'
import { Area } from '../../api/Area'
import { ask } from '../../api/ask'
import type { AccountItem } from '../../api/gen/types'
import { queries } from '../../api/queries'
import { Reason } from '../../api/Reason'
import { useChange } from '../../api/useChange'
import { useDialog } from '../../api/useDialog'
import { Empty } from '../../ui/Empty'
import { Icon } from '../../ui/Icon'
import { Menu, MenuItem, MenuLine } from '../../ui/Menu'
import { complain, say } from '../../ui/messages'
import { Moment } from '../../ui/Moment'
import { Face, MarginPart } from '../../ui/small'
import { keepFocus } from '../../ui/useKeptFocus'
import { rowButtonClass, rowClass } from '../projects'
import type { AccountChange } from './ChangeAccount'
import { More, SearchField, TwoHead } from './parts'
import { adminQueries, wordsOf } from './queries'

/** Everybody who has an account on this server. */
export function Accounts() {
  const { formatMessage } = useIntl()
  const navigate = useNavigate()
  const q = wordsOf(useSearch({ from: '/admin/$page' }))
  const shown = useDeferredValue(q) // the old list stays until the new one is there
  return (
    <>
      <TwoHead of="people" />
      <SearchField label={formatMessage({ id: 'admin.people.search' })} q={q} onChange={q => void navigate({ to: '/admin/$page', params: { page: 'people' }, search: { q }, replace: true })} />
      <Area failed={<FormattedMessage id="admin.people.failed" />}>
        <List q={shown} />
      </Area>
    </>
  )
}

function List({ q }: { q?: string }) {
  const list = useSuspenseInfiniteQuery(adminQueries.people(q))
  const all = list.data.pages.flatMap(p => p.items)
  const [open, setOpen] = useState<{ what: AccountChange; person: AccountItem; isOpen: boolean }>()
  const dialog = useDialog(() => import('./ChangeAccount').then(m => m.ChangeAccount))
  const begin = (what: AccountChange, person: AccountItem) => {
    setOpen({ what, person, isOpen: true })
    void dialog.load()
  }
  // As it is in the list by now, which may have changed since the dialog was opened.
  const person = open && (all.find(p => p.id === open.person.id) ?? open.person)
  return (
    <MarginPart margin={<FormattedMessage id="admin.people.accounts" />} as="div">
      {!all.length && <Empty text={<FormattedMessage id="admin.people.none" />} />}
      <ul>
        {all.map(p => (
          <Row key={p.id} person={p} onPick={what => begin(what, p)} />
        ))}
      </ul>
      <More list={list} />
      {open && person && dialog.show({ what: open.what, person, open: open.isOpen, onClose: () => setOpen({ ...open, isOpen: false }) })}
    </MarginPart>
  )
}

function Row({ person: p, onPick }: { person: AccountItem; onPick: (what: AccountChange) => void }) {
  const { formatMessage } = useIntl()
  const navigate = useNavigate()
  const client = useQueryClient()
  const isMe = useSuspenseQuery(queries.me).data.id === p.id
  const activate = useChange({
    mutationFn: () => ask('PATCH /admin/people/{id}', { path: { id: p.id }, body: { active: true } }),
    onSuccess: async () => {
      await client.invalidateQueries({ queryKey: ['admin', 'people'] })
      keepFocus(`[data-account-menu="${p.id}"]`)
      say(<FormattedMessage id="admin.person.activated" values={{ name: p.name }} />)
    },
    onError: fault => complain(<Reason fault={fault} changing />),
  })
  const facts = [
    isMe && <FormattedMessage key="me" id="admin.person.me" />,
    p.is_instance_admin && <FormattedMessage key="admin" id="admin.person.is_admin" />,
    p.has_second_step && <FormattedMessage key="second" id="admin.person.has_second_step" />,
    p.deactivated_at ? (
      <FormattedMessage key="off" id="admin.person.is_deactivated" values={{ when: <Moment at={p.deactivated_at} /> }} />
    ) : p.last_used_at ? (
      <FormattedMessage key="here" id="admin.person.last_here" values={{ when: <Moment at={p.last_used_at} /> }} />
    ) : (
      <FormattedMessage key="away" id="admin.person.not_here" />
    ),
  ].filter(f => !!f)
  return (
    <li className={rowClass} data-person-row data-account={p.email}>
      <Face name={p.name} />
      <span className="min-w-0 flex-1 py-1 wrap-anywhere">
        {p.name}
        <span className="block text-muted">{p.email}</span>
        <span className="block text-small text-muted">
          <FormattedList type="unit" value={facts} />
        </span>
      </span>
      <Menu
        name={p.name}
        align="end"
        trigger={
          <button type="button" className={rowButtonClass} aria-label={formatMessage({ id: 'admin.person.menu' }, { name: p.name })} data-account-menu={p.id}>
            <Icon name="dots-three" />
          </button>
        }
      >
        <MenuItem icon="file-text" onPick={() => void navigate({ to: '/admin/$page', params: { page: 'security-log' }, search: { person: p.id } })}>
          <FormattedMessage id="admin.person.log" />
        </MenuItem>
        <MenuItem icon="sign-out" onPick={() => onPick('sign_out')}>
          <FormattedMessage id="admin.person.sign_out" />
        </MenuItem>
        {p.has_second_step && (
          <MenuItem icon="phone" onPick={() => onPick('second_step')}>
            <FormattedMessage id="admin.person.second_step" />
          </MenuItem>
        )}
        {(p.is_instance_admin || !p.deactivated_at) && (
          <MenuItem icon="shield-check" onPick={() => onPick(p.is_instance_admin ? 'no_admin' : 'admin')}>
            <FormattedMessage id={p.is_instance_admin ? 'admin.person.no_admin' : 'admin.person.admin'} />
          </MenuItem>
        )}
        {!isMe && <MenuLine />}
        {!isMe &&
          (p.deactivated_at ? (
            <MenuItem icon="check" onPick={() => activate.mutate()}>
              <FormattedMessage id="admin.person.activate" />
            </MenuItem>
          ) : (
            <MenuItem icon="lock-simple" danger onPick={() => onPick('deactivate')}>
              <FormattedMessage id="admin.person.deactivate" />
            </MenuItem>
          ))}
        {!isMe && (
          <MenuItem icon="trash" danger onPick={() => onPick('delete')}>
            <FormattedMessage id="admin.person.delete" />
          </MenuItem>
        )}
      </Menu>
    </li>
  )
}
