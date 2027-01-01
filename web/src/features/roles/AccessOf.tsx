import '../../i18n/people'
import '../../i18n/roles'
import { infiniteQueryOptions, useSuspenseInfiniteQuery, useSuspenseQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import type { ReactNode } from 'react'
import { FormattedList, FormattedMessage } from 'react-intl'
import { Area } from '../../api/Area'
import { ask } from '../../api/ask'
import type { AccessReason, WorkspaceBody } from '../../api/gen/types'
import { queries } from '../../api/queries'
import { Button } from '../../ui/Button'
import { Empty } from '../../ui/Empty'
import { Missing } from '../../ui/Missing'
import { MarginPart } from '../../ui/small'
import { Head } from '../account'
import { Can } from './Can'
import { Unfold } from './Unfold'

const access = (workspace: string, person: string) =>
  infiniteQueryOptions({
    queryKey: ['workspace', workspace, 'access', person],
    queryFn: ({ signal, pageParam }) =>
      ask('GET /workspaces/{workspace_id}/members/{user_id}/access', { signal, path: { workspace_id: workspace, user_id: person }, query: { ...(pageParam && { cursor: pageParam }) } }),
    initialPageParam: '',
    getNextPageParam: last => last.next_cursor,
  })

/** What somebody may do, and because of which role. */
export function AccessOf({ workspace, person }: { workspace: WorkspaceBody; person: string }) {
  const { data: members } = useSuspenseQuery(queries.members(workspace.id))
  const member = members.find(m => m.id === person)
  if (!member) return <Missing />
  return (
    <>
      <Head title={member.name} />
      <Area failed={<FormattedMessage id="roles.access.failed" />}>
        <Shown workspace={workspace} person={person} />
      </Area>
    </>
  )
}

function Shown({ workspace, person }: { workspace: WorkspaceBody; person: string }) {
  const { data, hasNextPage, fetchNextPage, isFetchingNextPage } = useSuspenseInfiniteQuery(access(workspace.id, person))
  const projects = data.pages.flatMap(p => p.projects)
  return (
    <>
      <MarginPart margin={<FormattedMessage id="roles.workspace" />} as="div">
        <div className="max-w-[40rem] px-2 pt-3 max-medium:px-4 max-medium:pt-0">
          <Because scope="workspace" reasons={data.pages[0]!.workspace} />
          <p className="pt-2">
            <Link to="/w/$slug/settings/people" params={{ slug: workspace.slug }}>
              <FormattedMessage id="roles.access.people" />
            </Link>
          </p>
        </div>
      </MarginPart>
      <MarginPart margin={<FormattedMessage id="roles.project" />} as="div">
        <p className="max-w-[40rem] px-2 pt-3 pb-2 max-medium:px-4">
          <FormattedMessage id="roles.access.projects" />
        </p>
        {projects.length ? (
          <ul>
            {projects.map(p => (
              <Unfold key={p.id} id={p.id} name={p.name} note={<FormattedList value={p.reasons.map((r, at) => <Name key={at} {...r} />)} />}>
                {p.archived && (
                  <p className="text-muted">
                    <FormattedMessage id="roles.access.archived" />
                  </p>
                )}
                <Because scope="project" reasons={p.reasons} />
              </Unfold>
            ))}
          </ul>
        ) : (
          <Empty text={<FormattedMessage id="roles.access.none" />} />
        )}
        {hasNextPage && (
          <div className="px-2 pt-2 max-medium:px-4">
            <Button working={isFetchingNextPage} onClick={() => void fetchNextPage()}>
              <FormattedMessage id="roles.access.more" />
            </Button>
          </div>
        )}
      </MarginPart>
    </>
  )
}

const Name = ({ role, custom_role }: AccessReason): ReactNode => custom_role?.name ?? <FormattedMessage id={`role.${role as 'owner'}`} />

/** With a single reason it stands above everything that follows from it, otherwise below each thing that one may do. */
function Because({ scope, reasons }: { scope: 'workspace' | 'project'; reasons: AccessReason[] }) {
  const said = (r: AccessReason, at: number) => <FormattedMessage key={at} id={`roles.because.${r.because}`} values={{ role: <Name {...r} /> }} />
  const permissions = [...new Set(reasons.flatMap(r => r.permissions))]
  return (
    <>
      {reasons.length === 1 && <p>{said(reasons[0]!, 0)}</p>}
      <Can
        scope={scope}
        permissions={permissions}
        note={reasons.length > 1 ? one => reasons.filter(r => r.permissions.includes(one)).map((r, at) => <span key={at} className="block">{said(r, at)}</span>) : undefined}
      />
    </>
  )
}
