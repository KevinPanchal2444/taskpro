import { useMutation, useQueryClient, useSuspenseQuery } from '@tanstack/react-query'
import { Link, useNavigate } from '@tanstack/react-router'
import { useState, type ReactNode } from 'react'
import { FormattedMessage, useIntl } from 'react-intl'
import { Area } from '../../api/Area'
import { ask } from '../../api/ask'
import type { PrivateItem, ProjectItem, WorkspaceBody } from '../../api/gen/types'
import { queries } from '../../api/queries'
import { useDialog } from '../../api/useDialog'
import { Button } from '../../ui/Button'
import { Empty } from '../../ui/Empty'
import { Icon } from '../../ui/Icon'
import { say } from '../../ui/messages'
import { MarginPart } from '../../ui/small'
import { keepFocus } from '../../ui/useKeptFocus'
import { Head } from '../account'
import { HeadButton } from '../navigation'
import { byName, toggleFavourite, useFavourites } from './favourites'
import { nameClass, noteClass, rowButtonClass, rowClass, wordsClass } from './looks'

/** From so many on they stand below their first letters. */
const manyProjects = 30

export function Projects({ workspace }: { workspace: WorkspaceBody }) {
  const { formatMessage } = useIntl()
  const { permissions } = workspace
  const [creating, setCreating] = useState(false)
  const dialog = useDialog(() => import('./NewProject').then(m => m.NewProject))
  const creates = permissions.includes('projects.create')
  const create = () => {
    setCreating(true)
    void dialog.load()
  }
  const failed = <FormattedMessage id="projects.failed" />
  return (
    <>
      <Head title={formatMessage({ id: 'projects.title' })}>
        {creates && (
          <HeadButton icon="plus" working={dialog.isLoading} onClick={create}>
            <FormattedMessage id="project.new" />
          </HeadButton>
        )}
      </Head>
      {creates && dialog.show({ workspace, open: creating, onClose: () => setCreating(false) })}
      <Area failed={failed}>
        <Active workspace={workspace} creates={creates} />
      </Area>
      {permissions.includes('projects.join') && (
        <Area failed={failed} loading={null}>
          <ToJoin workspace={workspace} />
        </Area>
      )}
      <Area failed={failed} loading={null}>
        <PutAway workspace={workspace} state="archived" />
        <PutAway workspace={workspace} state="deleted" />
      </Area>
    </>
  )
}

function Active({ workspace, creates }: { workspace: WorkspaceBody; creates: boolean }) {
  const { data } = useSuspenseQuery(queries.projects(workspace.id))
  const favourites = useFavourites()
  const sorted = byName(data)
  if (!sorted.length)
    return (
      <MarginPart margin={null} as="div">
        <Empty text={<FormattedMessage id={creates ? 'projects.none' : 'projects.none.member'} />} />
      </MarginPart>
    )
  const letterOf = ({ name }: ProjectItem) => [...name][0]!.toLocaleUpperCase()
  const groups: [string, ReactNode][] =
    sorted.length < manyProjects ? [['', <FormattedMessage key="" id="projects.active" />]] : [...new Set(sorted.map(letterOf))].map(letter => [letter, letter])
  return groups.map(([letter, margin]) => (
    <MarginPart key={letter} margin={margin}>
      {sorted
        .filter(p => !letter || letterOf(p) === letter)
        .map(p => (
          <Row key={p.id} workspace={workspace} project={p}>
            <Favourite project={p} isOne={favourites.includes(p.id)} />
          </Row>
        ))}
    </MarginPart>
  ))
}

function Favourite({ project: { id, name }, isOne }: { project: ProjectItem; isOne: boolean }) {
  const { formatMessage } = useIntl()
  return (
    <button type="button" className={rowButtonClass} aria-pressed={isOne} aria-label={formatMessage({ id: 'project.favourite' }, { name })} onClick={() => toggleFavourite(id)}>
      <Icon name={isOne ? 'star-fill' : 'star'} />
    </button>
  )
}

function Row({ workspace, project: { key, name, role, visibility }, children }: { workspace: WorkspaceBody; project: ProjectItem; children: ReactNode }) {
  return (
    <li className={rowClass} data-person-row>
      <span className={wordsClass}>
        <Link to="/w/$slug/p/$key" params={{ slug: workspace.slug, key }} className={`${nameClass} font-[500] text-inherit no-underline hover:underline`} title={name}>
          {name}
        </Link>
        <span className={`${noteClass} flex shrink-0 gap-x-4`}>
          {visibility === 'private' && (
            <span>
              <FormattedMessage id="project.private" />
            </span>
          )}
          <span>
            <FormattedMessage id={`role.${role}`} />
          </span>
        </span>
      </span>
      {children}
    </li>
  )
}

/** What is archived can still be read. What was deleted can only be brought back. */
function PutAway({ workspace, state }: { workspace: WorkspaceBody; state: 'archived' | 'deleted' }) {
  const { formatMessage } = useIntl()
  const client = useQueryClient()
  const { data } = useSuspenseQuery(queries.projectsPutAway(workspace.id, state))
  const restore = useMutation({
    mutationFn: ({ id }: ProjectItem) => ask('POST /workspaces/{workspace_id}/projects/{id}/restore', { path: { workspace_id: workspace.id, id } }),
    onSuccess: async (_, { name }) => {
      await client.invalidateQueries({ queryKey: queries.projects(workspace.id).queryKey })
      keepFocus('main')
      say(<FormattedMessage id="project.restored" values={{ name }} />)
    },
  })
  if (!data.length) return null
  return (
    <MarginPart margin={<FormattedMessage id={`projects.${state}`} />}>
      {byName(data).map(p =>
        state === 'archived' ? (
          <Row key={p.id} workspace={workspace} project={p}>
            {null}
          </Row>
        ) : (
          <li key={p.id} className={rowClass} data-person-row>
            <span className={nameClass} title={p.name}>
              {p.name}
            </span>
            <Button
              aria-label={formatMessage({ id: 'project.restore.one' }, { name: p.name })}
              working={restore.isPending && restore.variables.id === p.id}
              onClick={() => restore.mutate(p)}
            >
              <FormattedMessage id="project.restore" />
            </Button>
          </li>
        ),
      )}
    </MarginPart>
  )
}

function ToJoin({ workspace: { id, slug } }: { workspace: WorkspaceBody }) {
  const client = useQueryClient()
  const navigate = useNavigate()
  const { data } = useSuspenseQuery(queries.projectsToJoin(id))
  const { data: members } = useSuspenseQuery(queries.members(id))
  const { formatList, formatMessage } = useIntl()
  const join = useMutation({
    mutationFn: (p: PrivateItem) => ask('POST /workspaces/{workspace_id}/projects/{id}/join', { path: { workspace_id: id, id: p.id } }),
    onSuccess: async (_, { key, name }) => {
      await client.invalidateQueries({ queryKey: queries.projects(id).queryKey })
      say(<FormattedMessage id="project.joined" values={{ name }} />)
      await navigate({ to: '/w/$slug/p/$key', params: { slug, key } })
    },
  })
  if (!data.length) return null
  const nameOf = (person: string) => members.find(m => m.id === person)?.name
  return (
    <MarginPart margin={<FormattedMessage id="projects.to_join" />}>
      {byName(data).map(p => {
        const managers = p.managers.map(nameOf).filter(name => name !== undefined)
        return (
          <li key={p.id} className={rowClass} data-person-row>
            <span className={wordsClass}>
              <span className={nameClass} title={p.name}>
                {p.name}
              </span>
              <span className={noteClass}>
                <FormattedMessage id="project.managers" values={{ count: managers.length, names: formatList(managers.toSorted()) }} />
              </span>
            </span>
            <Button
              aria-label={formatMessage({ id: 'project.join.one' }, { name: p.name })}
              working={join.isPending && join.variables.id === p.id}
              onClick={() => join.mutate(p)}
            >
              <FormattedMessage id="project.join" />
            </Button>
          </li>
        )
      })}
    </MarginPart>
  )
}
