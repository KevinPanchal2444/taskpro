import { useQueryClient, useSuspenseInfiniteQuery } from '@tanstack/react-query'
import { useNavigate, useSearch } from '@tanstack/react-router'
import { useDeferredValue, useState } from 'react'
import { FormattedDate, FormattedList, FormattedMessage, useIntl } from 'react-intl'
import { Area } from '../../api/Area'
import { ask } from '../../api/ask'
import type { WorkspaceSummary } from '../../api/gen/types'
import { Reason } from '../../api/Reason'
import { useChange } from '../../api/useChange'
import { useDialog } from '../../api/useDialog'
import { Button } from '../../ui/Button'
import { Empty } from '../../ui/Empty'
import { complain, say } from '../../ui/messages'
import { Moment } from '../../ui/Moment'
import { MarginPart, rowWidthClass } from '../../ui/small'
import { keepFocus } from '../../ui/useKeptFocus'
import { useSize } from '../../ui/useSize'
import { Head } from '../account'
import { More, SearchField } from './parts'
import { adminQueries, wordsOf } from './queries'

/** All workspaces of the server with their sizes and owners, and nothing of what is inside. */
export function Workspaces() {
  const { formatMessage } = useIntl()
  const navigate = useNavigate()
  const q = wordsOf(useSearch({ from: '/admin/$page' }))
  const shown = useDeferredValue(q) // the old list stays until the new one is there
  return (
    <>
      <Head title={formatMessage({ id: 'admin.title.workspaces' })} />
      <SearchField label={formatMessage({ id: 'admin.workspaces.search' })} q={q} onChange={q => void navigate({ to: '/admin/$page', params: { page: 'workspaces' }, search: { q }, replace: true })} />
      <Area failed={<FormattedMessage id="admin.workspaces.failed" />}>
        <List q={shown} />
      </Area>
    </>
  )
}

function List({ q }: { q?: string }) {
  const list = useSuspenseInfiniteQuery(adminQueries.workspaces(q))
  const all = list.data.pages.flatMap(p => p.items)
  const [open, setOpen] = useState<{ workspace: WorkspaceSummary; isOpen: boolean }>()
  const dialog = useDialog(() => import('./NameOwner').then(m => m.NameOwner))
  const begin = (workspace: WorkspaceSummary) => {
    setOpen({ workspace, isOpen: true })
    void dialog.load()
  }
  return (
    <MarginPart margin={<FormattedMessage id="admin.title.workspaces" />} as="div">
      {!all.length && <Empty text={<FormattedMessage id="admin.workspaces.none" />} />}
      <ul>
        {all.map(w => (
          <Row key={w.id} workspace={w} isLoading={dialog.isLoading && open?.workspace.id === w.id} onName={() => begin(w)} />
        ))}
      </ul>
      <More list={list} />
      {open && dialog.show({ workspace: open.workspace, open: open.isOpen, onClose: () => setOpen({ ...open, isOpen: false }) })}
    </MarginPart>
  )
}

function Row({ workspace: w, isLoading, onName }: { workspace: WorkspaceSummary; isLoading: boolean; onName: () => void }) {
  const { formatMessage } = useIntl()
  const size = useSize()
  const client = useQueryClient()
  const restore = useChange({
    mutationFn: () => ask('POST /admin/workspaces/{id}/restore', { path: { id: w.id } }),
    onSuccess: async () => {
      await client.invalidateQueries({ queryKey: ['admin', 'workspaces'] })
      keepFocus('main h1')
      say(<FormattedMessage id="admin.workspace.restored" values={{ name: w.name }} />)
    },
    onError: fault => complain(<Reason fault={fault} changing />),
  })
  const owners = w.owners.filter(o => o.active)
  return (
    <li className={`${rowWidthClass} flex min-h-[3rem] items-center gap-3 px-2 py-2 max-medium:px-4`} data-person-row data-workspace={w.slug}>
      <span className="min-w-0 flex-1 wrap-anywhere">
        {w.name}
        <span className="block text-muted">
          <FormattedMessage id="admin.workspace.size" values={{ people: w.people, tasks: w.tasks, files: size(w.file_bytes) }} />
        </span>
        {owners.length > 0 ? (
          <span className="block text-muted">
            <FormattedMessage id="admin.workspace.owners" values={{ count: owners.length, names: <FormattedList value={owners.map(o => o.name)} /> }} />
          </span>
        ) : (
          <span className="block text-danger">
            <FormattedMessage id={w.candidates.length || w.deleted_at ? 'admin.workspace.ownerless' : 'admin.workspace.nobody'} />
          </span>
        )}
        {w.deleted_at && (
          <span className="block">
            {w.restorable_until ? (
              <FormattedMessage id="admin.workspace.deleted" values={{ when: <Moment at={w.deleted_at} />, until: <FormattedDate value={w.restorable_until} dateStyle="long" /> }} />
            ) : (
              <FormattedMessage id="admin.workspace.deleted.empty" values={{ when: <Moment at={w.deleted_at} /> }} />
            )}
          </span>
        )}
      </span>
      {w.deleted_at ? (
        w.restorable_until && (
          <Button working={restore.isPending} aria-label={formatMessage({ id: 'admin.workspace.restore.this' }, { name: w.name })} onClick={() => restore.mutate()}>
            <FormattedMessage id="admin.workspace.restore" />
          </Button>
        )
      ) : (
        !owners.length &&
        w.candidates.length > 0 && (
          <Button working={isLoading} aria-label={formatMessage({ id: 'admin.workspace.name_owner.this' }, { name: w.name })} onClick={onName}>
            <FormattedMessage id="admin.workspace.name_owner" />
          </Button>
        )
      )}
    </li>
  )
}
