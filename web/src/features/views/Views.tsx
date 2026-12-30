import '../../i18n/lists'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useNavigate, useSearch } from '@tanstack/react-router'
import { useState } from 'react'
import { FormattedMessage, useIntl } from 'react-intl'
import { ask } from '../../api/ask'
import type { ProjectBody, ViewItem, WorkspaceBody } from '../../api/gen/types'
import { queries } from '../../api/queries'
import { useDialog } from '../../api/useDialog'
import { Button, plainClass } from '../../ui/Button'
import { Icon } from '../../ui/Icon'
import { say } from '../../ui/messages'
import { opens } from '../../ui/opens'
import { useShown, type Shown } from '../tasks'
import { viewOf } from './kept'

const loadSaveView = () => import('./SaveView').then(m => m.SaveView)
const ViewMenu = opens(() => import('./ViewMenu').then(m => m.ViewMenu))

type Props = { workspace: WorkspaceBody; project?: ProjectBody }

/** Makes a view of what the page shows. It stands there when there is something to save. */
export function SaveAs({ workspace, project, always }: Props & { always?: boolean }) {
  const { shown } = useShown()
  const [isOpen, setOpen] = useState(false)
  const dialog = useDialog(loadSaveView)
  if (!workspace.permissions.includes('views.own') || !(always || shown.filter || shown.sort || shown.columns || shown.finished)) return null
  return (
    <>
      <Button
        working={dialog.isLoading}
        onClick={() => {
          setOpen(true)
          void dialog.load()
        }}
      >
        <FormattedMessage id="view.save_as" />
      </Button>
      {dialog.show({ workspace, project, shown, open: isOpen, onClose: () => setOpen(false) })}
    </>
  )
}

const parts = ['layout', 'finished', 'filter', 'sort', 'columns'] as const

/** On the page of a view that somebody has changed: save it, save another one, or go back to it. */
export function SaveChanges({ workspace, project, view }: Props & { view: ViewItem }) {
  const { shown } = useShown()
  const address = useSearch({ strict: false }) as Shown
  const navigate = useNavigate()
  const client = useQueryClient()
  const { data: me } = useQuery(queries.me)
  const reset = () => navigate({ to: '.', search: old => ({ ...old, ...Object.fromEntries(parts.map(part => [part, undefined])) }), replace: true })
  const save = useMutation({
    mutationFn: () => ask('PATCH /workspaces/{workspace_id}/views/{id}', { path: { workspace_id: workspace.id, id: view.id }, body: viewOf(project?.id, shown) }),
    onSuccess: async () => {
      await client.invalidateQueries({ queryKey: queries.views(workspace.id).queryKey })
      await reset()
      say(<FormattedMessage id="view.saved" values={{ name: view.name }} />)
    },
  })
  if (!parts.some(part => address[part] !== undefined)) return null
  return (
    <>
      {me?.id === view.owner_id && workspace.permissions.includes('views.own') && (
        <Button working={save.isPending} onClick={() => save.mutate()}>
          <FormattedMessage id="view.save" />
        </Button>
      )}
      <SaveAs workspace={workspace} project={project} always />
      <Button onClick={() => void reset()}>
        <FormattedMessage id="view.reset" />
      </Button>
    </>
  )
}

/** What the owner of a view can do with it. `onDeleted` leaves its page. */
export function ViewActions({ workspace, view, onDeleted }: { workspace: WorkspaceBody; view: ViewItem; onDeleted?: () => Promise<void> }) {
  const { formatMessage } = useIntl()
  const { data: me } = useQuery(queries.me)
  const [asked, setAsked] = useState<{ what: 'change' | 'delete'; open: boolean }>()
  const change = useDialog(loadSaveView)
  const remove = useDialog(() => import('./DeleteView').then(m => m.DeleteView))
  if (me?.id !== view.owner_id || !workspace.permissions.includes('views.own')) return null
  const pick = (what: 'change' | 'delete') => () => {
    setAsked({ what, open: true })
    void (what === 'change' ? change : remove).load()
  }
  const name = formatMessage({ id: 'view.more' }, { name: view.name })
  const dialog = { workspace, view, open: !!asked?.open, onClose: () => asked && setAsked({ ...asked, open: false }) }
  return (
    <>
      <ViewMenu
        name={name}
        onChange={pick('change')}
        onDelete={pick('delete')}
        trigger={
          <button type="button" className={plainClass} aria-label={name} data-view-actions={view.id}>
            <Icon name="dots-three" />
          </button>
        }
      />
      {asked?.what === 'change' && change.show(dialog)}
      {asked?.what === 'delete' && remove.show({ ...dialog, onDeleted })}
    </>
  )
}
