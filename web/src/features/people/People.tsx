import '../../i18n/people'
import { useMutation, useQuery, useQueryClient, useSuspenseQuery } from '@tanstack/react-query'
import { useNavigate } from '@tanstack/react-router'
import { useState } from 'react'
import { FormattedMessage, useIntl } from 'react-intl'
import { Area } from '../../api/Area'
import { ask } from '../../api/ask'
import { faceOf } from '../../api/files'
import { queries } from '../../api/queries'
import { roles as customRoles } from '../../api/roles'
import { useDialog } from '../../api/useDialog'
import type { InvitationItem, MemberItem, WorkspaceBody } from '../../api/gen/types'
import { Button, endsClass, plainClass } from '../../ui/Button'
import { Dialog } from '../../ui/Dialog'
import { Glide } from '../../ui/Glide'
import { Icon } from '../../ui/Icon'
import { Menu, MenuItem, MenuLine } from '../../ui/Menu'
import { say } from '../../ui/messages'
import { Day } from '../../ui/Moment'
import { Face, MarginPart, rowWidthClass } from '../../ui/small'
import { keepFocus } from '../../ui/useKeptFocus'
import { Head } from '../account'
import { HeadButton } from '../navigation'
import { LinkToCopy } from './LinkToCopy'
import { parts } from './parts'
import { rightsOver } from './rights'

const personClass =
  `${rowWidthClass} grid min-h-[3rem] grid-cols-[2rem_minmax(0,1fr)_minmax(0,1.2fr)_9.5rem_var(--control-list)] items-center gap-x-3 gap-y-0 rounded-control px-2 [transition:background_var(--time-quick)] *:first:max-medium:size-[2rem] *:first:max-medium:row-[1/span_3] *:first:@max-page-medium/page:row-[1/span_3] hover:bg-hover max-medium:grid-cols-[2.5rem_minmax(0,1fr)_3rem] max-medium:rounded-none max-medium:py-2 max-medium:ps-4 max-medium:pe-1 @max-page-medium/page:grid-cols-[2rem_minmax(0,1fr)_var(--control-list)] @max-page-medium/page:py-2`
const detailClass = 'truncate text-muted @max-page-medium/page:col-2 max-medium:col-2'
const buttonPlaceClass = `${plainClass} -col-2 max-medium:col-3 max-medium:row-[1/span_3] max-medium:size-[3rem] @max-page-medium/page:col-3 @max-page-medium/page:row-[1/span_3]`

const roles = ['owner', 'admin', 'member', 'guest'] as const

export function People({ workspace }: { workspace: WorkspaceBody }) {
  const { formatMessage } = useIntl()
  const [inviting, setInviting] = useState(false)
  const dialog = useDialog(() => import('./Invite').then(m => m.Invite))
  const invite = () => {
    setInviting(true)
    void dialog.load()
  }
  const invites = workspace.permissions.includes('invitations.manage')
  return (
    <>
      <Head title={formatMessage({ id: 'people.title' })}>
        {invites && (
          <HeadButton icon="plus" working={dialog.isLoading} onClick={invite}>
            <FormattedMessage id="invite.title" />
          </HeadButton>
        )}
      </Head>
      {invites && dialog.show({ workspaceId: workspace.id, open: inviting, onClose: () => setInviting(false) })}
      <Area failed={<FormattedMessage id="people.failed" />}>
        <Members workspace={workspace} />
      </Area>
      {invites && (
        <Area failed={<FormattedMessage id="invitations.failed" />}>
          <Invitations workspaceId={workspace.id} />
        </Area>
      )}
    </>
  )
}

/** A fixed role, or one that the workspace has made itself. */
type Given = Pick<MemberItem, 'role' | 'custom_role'>

function useRoleChange(workspaceId: string) {
  const client = useQueryClient()
  const change = useMutation({
    mutationFn: ({ person, now: { role, custom_role } }: { person: MemberItem; now: Given }) => {
      const path = { workspace_id: workspaceId, user_id: person.id }
      if (custom_role) return ask('PATCH /workspaces/{workspace_id}/members/{user_id}', { path, body: { role_id: custom_role.id } })
      if (role === 'owner') return ask('PUT /workspaces/{workspace_id}/owners/{user_id}', { path })
      if (person.role === 'owner') return ask('DELETE /workspaces/{workspace_id}/owners/{user_id}', { path })
      return ask('PATCH /workspaces/{workspace_id}/members/{user_id}', { path, body: { role } })
    },
    onSuccess: async (_, { person, now }) => {
      // Also the invitations: those of somebody who gets another role end.
      await client.invalidateQueries({ queryKey: queries.workspace(workspaceId).queryKey })
      keepFocus(`[data-person="${person.id}"]`)
      const undo = { name: <FormattedMessage id="action.undo" />, run: () => change.mutate({ person: { ...person, ...now }, now: person }) }
      // Whoever stops being an owner is an admin, so there is no single way back to member or guest.
      const canUndo = now.role !== 'owner' || person.role === 'admin'
      const values = { name: person.name, role: now.custom_role?.name }
      say(<FormattedMessage id={now.custom_role ? 'people.now.custom' : `people.now.${now.role}`} values={values} />, canUndo ? undo : undefined)
    },
  })
  return change.mutate
}

function Members({ workspace }: { workspace: WorkspaceBody }) {
  const { data: members } = useSuspenseQuery(queries.members(workspace.id))
  const { data: me } = useSuspenseQuery(queries.me)
  const manages = workspace.permissions.includes('members.manage')
  const { data: custom = [] } = useQuery({ ...customRoles(workspace.id), enabled: manages })
  const change = useRoleChange(workspace.id)
  const [leaving, setLeaving] = useState<{ person: MemberItem; open: boolean }>()
  const sorted = members.toSorted((a, b) => a.name.localeCompare(b.name))
  return (
    <>
      <Glide>
        {parts(roles, sorted).map(({ key, name, people }) => (
          <MarginPart key={key} margin={name}>
            {people.map(m => (
              <Member
                key={m.id}
                person={m}
                picture={faceOf(workspace.id, m)}
                isMe={m.id === me.id}
                rights={rightsOver(m, me.id, workspace, custom)}
                slug={manages ? workspace.slug : undefined}
                onRole={now => change({ person: m, now })}
                onRemove={() => setLeaving({ person: m, open: true })}
              />
            ))}
          </MarginPart>
        ))}
      </Glide>
      <Remove workspaceId={workspace.id} {...leaving} onClose={() => setLeaving(old => old && { ...old, open: false })} />
    </>
  )
}

type MemberProps = {
  person: MemberItem
  picture?: string
  isMe: boolean
  rights: ReturnType<typeof rightsOver>
  /** For the way to the page that says what somebody may do; without it there is none. */
  slug?: string
  onRole: (now: Given) => void
  onRemove: () => void
}

function Member({ person, picture, isMe, rights, slug, onRole, onRemove }: MemberProps) {
  const { formatMessage, formatDate } = useIntl()
  const navigate = useNavigate()
  const date = formatDate(person.joined_at, { month: 'long', year: 'numeric' })
  return (
    <li className={personClass} data-person-row data-glide={person.id}>
      <Face name={person.name} picture={picture} />
      <span className="truncate" title={person.name}>
        {isMe ? <FormattedMessage id="people.me" values={{ name: person.name }} /> : person.name}
      </span>
      <span className={detailClass} title={person.email}>
        {person.email}
      </span>
      <span className={detailClass}>
        <FormattedMessage id="people.since" values={{ date }} />
      </span>
      {(slug || rights.roles.length > 0) && (
        <Menu
          name={person.name}
          align="end"
          trigger={
            <button type="button" className={buttonPlaceClass} aria-label={formatMessage({ id: 'people.change' }, { name: person.name })} data-person={person.id}>
              <Icon name="dots-three" />
            </button>
          }
        >
          {slug && (
            <MenuItem icon="list-checks" onPick={() => void navigate({ to: '/w/$slug/settings/people/$id', params: { slug, id: person.id } })}>
              <FormattedMessage id="people.access" />
            </MenuItem>
          )}
          {slug && rights.roles.length > 0 && <MenuLine />}
          {rights.roles.map(role => (
            <MenuItem key={role} icon="user" onPick={() => onRole({ role, custom_role: null })}>
              <FormattedMessage id={`people.make.${role}`} />
            </MenuItem>
          ))}
          {rights.custom.map(({ id, name }) => (
            <MenuItem key={id} icon="user" onPick={() => onRole({ role: 'member', custom_role: { id, name } })}>
              <FormattedMessage id="people.make.custom" values={{ role: name }} />
            </MenuItem>
          ))}
          {rights.remove && (
            <>
              <MenuLine />
              <MenuItem icon="trash" danger onPick={onRemove}>
                <FormattedMessage id="people.remove" />
              </MenuItem>
            </>
          )}
        </Menu>
      )}
    </li>
  )
}

function Remove({ workspaceId, person, open = false, onClose }: { workspaceId: string; person?: MemberItem; open?: boolean; onClose: () => void }) {
  const client = useQueryClient()
  const name = person?.name
  const remove = useMutation({
    mutationFn: (id: string) => ask('DELETE /workspaces/{workspace_id}/members/{user_id}', { path: { workspace_id: workspaceId, user_id: id } }),
    onSuccess: async () => {
      await client.invalidateQueries({ queryKey: queries.workspace(workspaceId).queryKey })
      say(<FormattedMessage id="people.removed" values={{ name }} />)
    },
    onSettled: onClose,
  })
  const returnTo = () => document.querySelector<HTMLElement>(`[data-person="${person?.id}"]`) ?? document.querySelector<HTMLElement>('main')
  return (
    <Dialog title={<FormattedMessage id="people.remove.title" values={{ name }} />} open={open} onClose={onClose} returnTo={returnTo}>
      <p className="mt-3">
        <FormattedMessage id="people.remove.text" />
      </p>
      <div className={endsClass}>
        <Button onClick={onClose}>
          <FormattedMessage id="people.keep" values={{ name }} />
        </Button>
        <Button kind="delete" working={remove.isPending} onClick={() => person && remove.mutate(person.id)}>
          <FormattedMessage id="people.remove" />
        </Button>
      </div>
    </Dialog>
  )
}

function Invitations({ workspaceId }: { workspaceId: string }) {
  const { formatMessage } = useIntl()
  const client = useQueryClient()
  const { data: open } = useSuspenseQuery(queries.invitations(workspaceId))
  const [link, setLink] = useState<{ address: string; link: string; open: boolean }>()
  const path = (i: InvitationItem) => ({ path: { workspace_id: workspaceId, id: i.id } })
  const fetchAgain = () => client.invalidateQueries({ queryKey: queries.invitations(workspaceId).queryKey })
  const resend = useMutation({
    mutationFn: (i: InvitationItem) => ask('POST /workspaces/{workspace_id}/invitations/{id}/resend', path(i)),
    onSuccess: async (sent, i) => {
      await fetchAgain()
      if (sent.link) return setLink({ address: i.email, link: sent.link, open: true })
      say(<FormattedMessage id="invite.sent" values={{ count: 1, address: i.email }} />)
    },
  })
  const cancel = useMutation({
    mutationFn: (i: InvitationItem) => ask('DELETE /workspaces/{workspace_id}/invitations/{id}', path(i)),
    onSuccess: async (_, i) => {
      await fetchAgain()
      keepFocus(`[data-person="${i.id}"]`)
      say(<FormattedMessage id="invitations.cancelled" values={{ address: i.email }} />)
    },
  })
  const close = () => setLink(old => old && { ...old, open: false })
  return (
    <>
      {open.length > 0 && (
        <MarginPart margin={<FormattedMessage id="invitations.title" />}>
          {open.map(i => (
            <li className={personClass} data-person-row key={i.id}>
              <Face name={i.email} />
              <span className="wrap-anywhere">{i.email}</span>
              <span className={detailClass}>
                <FormattedMessage id={`invitations.as.${i.role}`} />
              </span>
              <span className={detailClass}>
                <FormattedMessage
                  id={new Date(i.expires_at) < new Date() ? 'invitations.ended' : 'invitations.ends'}
                  values={{ day: <Day day={new Date(i.expires_at).toLocaleDateString('sv')} /> }}
                />
              </span>
              <Menu
                name={i.email}
                align="end"
                trigger={
                  <button
                    type="button"
                    className={buttonPlaceClass}
                    aria-label={formatMessage({ id: 'invitations.change' }, { address: i.email })}
                    data-person={i.id}
                  >
                    <Icon name="dots-three" />
                  </button>
                }
              >
                <MenuItem icon="envelope-simple" onPick={() => resend.mutate(i)}>
                  <FormattedMessage id="invitations.resend" />
                </MenuItem>
                <MenuLine />
                <MenuItem icon="trash" danger onPick={() => cancel.mutate(i)}>
                  <FormattedMessage id="invitations.cancel" />
                </MenuItem>
              </Menu>
            </li>
          ))}
        </MarginPart>
      )}
      <Dialog title={<FormattedMessage id="invite.results" />} open={!!link?.open} onClose={close}>
        {link && <LinkToCopy {...link} />}
        <div className={endsClass}>
          <Button kind="main" onClick={close}>
            <FormattedMessage id="action.close" />
          </Button>
        </div>
      </Dialog>
    </>
  )
}
