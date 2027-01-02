import { useSuspenseQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import type { ReactNode } from 'react'
import { FormattedMessage, useIntl } from 'react-intl'
import { signOut } from '../../api/ask'
import type { ProfileBody } from '../../api/gen/types'
import { faceOf } from '../../api/files'
import { queries } from '../../api/queries'
import { Icon } from '../../ui/Icon'
import { itemClass } from '../../ui/menuLooks'
import { Face } from '../../ui/small'
import { Entry, Frame, PageHead, Panel, Sign } from '../navigation'

const itemLooks = `${itemClass} w-full text-inherit no-underline focus-visible:bg-selected`
const symbolClass = 'text-[1.125rem] text-muted'
const spineButtonClass =
  'flex min-h-[2.5rem] w-full items-center gap-3 rounded-control px-2 [transition:background_var(--time-quick)] hover:bg-ink/6 max-wide:justify-center max-wide:px-0 max-medium:hidden'

function WorkspaceLinks() {
  const { workspaces, can_create_workspaces } = useSuspenseQuery(queries.me).data
  return (
    <>
      {workspaces.map(w => (
        <Link key={w.id} to="/w/$slug" params={{ slug: w.slug }} className={itemLooks}>
          <Icon name="house" className={symbolClass} />
          <span className="min-w-0">{w.name}</span>
        </Link>
      ))}
      {can_create_workspaces && (
        <Link to="/w/new" className={itemLooks}>
          <Icon name="plus" className={symbolClass} />
          <FormattedMessage id="workspace.new" />
        </Link>
      )}
    </>
  )
}

function PersonLinks() {
  const { is_instance_admin } = useSuspenseQuery(queries.me).data
  return (
    <>
      {is_instance_admin && (
        <Link to="/admin/$page" params={{ page: 'state' }} className={itemLooks}>
          <Icon name="shield-check" className={symbolClass} />
          <FormattedMessage id="admin.title" />
        </Link>
      )}
      <Link to="/account/profile" className={itemLooks}>
        <Icon name="user" className={symbolClass} />
        <FormattedMessage id="account.title" />
      </Link>
      <button type="button" className={itemLooks} onClick={signOut}>
        <Icon name="sign-out" className={symbolClass} />
        <FormattedMessage id="sign_out.action" />
      </button>
    </>
  )
}

/** One's own picture. It comes through any of one's workspaces, so without one there is none. */
export const pictureOf = (me: ProfileBody) => faceOf(me.workspaces[0]?.id, me)

/** The head of every page of somebody who is signed in. */
export function Head({ title, children }: { title: string; children?: ReactNode }) {
  const me = useSuspenseQuery(queries.me).data
  const links = (
    <>
      <WorkspaceLinks />
      <PersonLinks />
    </>
  )
  return (
    <PageHead title={title} person={me.name} picture={pictureOf(me)} links={links}>
      {children}
    </PageHead>
  )
}

/** At the top of the navigation: where one is, and the way to the other workspaces. */
export function PlaceButton({ name }: { name: string }) {
  const title = useIntl().formatMessage({ id: 'workspace.choose' }, { name })
  return (
    <Panel
      name={title}
      trigger={
        <button type="button" className={`${spineButtonClass} mb-3 font-[620]`} aria-label={title}>
          <Sign />
          <span className="min-w-0 flex-1 truncate max-wide:hidden">{name}</span>
          <span className="max-wide:hidden">
            <Icon name="caret-down" className="text-[0.875rem]" />
          </span>
        </button>
      }
    >
      <WorkspaceLinks />
    </Panel>
  )
}

/** At the lower end of the navigation. */
export function PersonButton() {
  const me = useSuspenseQuery(queries.me).data
  const { name } = me
  const title = useIntl().formatMessage({ id: 'account.open' }, { name })
  return (
    <Panel
      name={title}
      trigger={
        <button type="button" className={spineButtonClass} aria-label={title}>
          <Face name={name} picture={pictureOf(me)} />
          <span className="min-w-0 truncate max-wide:hidden">{name}</span>
        </button>
      }
    >
      <PersonLinks />
    </Panel>
  )
}

export function AccountFrame({ children }: { children: ReactNode }) {
  const { formatMessage } = useIntl()
  const entries = (
    <>
      <Entry icon="user" name={formatMessage({ id: 'account.profile' })} to="/account/profile" />
      <Entry icon="bell" name={formatMessage({ id: 'account.notifications' })} to="/account/notifications" />
      <Entry icon="lock-simple" name={formatMessage({ id: 'account.security' })} to="/account/security" />
      <Entry icon="devices" name={formatMessage({ id: 'account.sessions' })} to="/account/sessions" />
    </>
  )
  return (
    <Frame place={<PlaceButton name={formatMessage({ id: 'account.title' })} />} entries={entries} person={<PersonButton />}>
      {children}
    </Frame>
  )
}
