import '../../i18n/people'
import { useMutation, useQueryClient, useSuspenseQuery } from '@tanstack/react-query'
import { useNavigate } from '@tanstack/react-router'
import { useState } from 'react'
import { FormattedMessage, useIntl } from 'react-intl'
import { Area } from '../../api/Area'
import { ask } from '../../api/ask'
import { faceOf } from '../../api/files'
import type { ProjectBody, ProjectPersonItem, WorkspaceBody } from '../../api/gen/types'
import { queries } from '../../api/queries'
import { useDialog } from '../../api/useDialog'
import { Button } from '../../ui/Button'
import { Glide } from '../../ui/Glide'
import { Icon } from '../../ui/Icon'
import { Menu, MenuItem, MenuLine } from '../../ui/Menu'
import { say } from '../../ui/messages'
import { Face, MarginPart } from '../../ui/small'
import { keepFocus } from '../../ui/useKeptFocus'
import { HeadButton } from '../navigation'
import { loadInvite } from '../people'
import { nameClass, noteClass, rowButtonClass, rowClass, wordsClass } from './looks'
import { projectRoles, rightsOverPerson, type ProjectRole } from './rights'
import { SettingsHead } from './SettingsHead'
import { WhoSees } from './WhoSees'

type Props = { workspace: WorkspaceBody; project: ProjectBody }

/** Who takes part, with which role, and who else can see the project. */
export function ProjectPeople({ workspace, project }: Props) {
  const [open, setOpen] = useState<'add' | 'invite' | 'access'>()
  const add = useDialog(() => import('./AddPeople').then(m => m.AddPeople))
  const invite = useDialog(loadInvite)
  const access = useDialog(() => import('./Access').then(m => m.Access))
  const manages = project.permissions.includes('project.members')
  const begin = (what: NonNullable<typeof open>, dialog: { load: () => Promise<void> }) => () => {
    setOpen(what)
    void dialog.load()
  }
  const onClose = () => setOpen(undefined)
  return (
    <>
      <SettingsHead workspace={workspace} project={project} page="people">
        {manages && (
          <HeadButton icon="plus" working={add.isLoading} onClick={begin('add', add)}>
            <FormattedMessage id="project.people.add" />
          </HeadButton>
        )}
      </SettingsHead>
      <Area failed={<FormattedMessage id="people.failed" />}>
        <MarginPart margin={<FormattedMessage id="project.access" />} as="div">
          <div className="max-w-[40rem] px-2 pt-[0.625rem] pb-2 wrap-anywhere max-medium:px-4 max-medium:pt-0">
            <p>
              <WhoSees workspace={workspace} project={project} />
            </p>
            {manages && (
              <div className="mt-3 flex flex-wrap gap-2">
                <Button working={access.isLoading} onClick={begin('access', access)}>
                  <FormattedMessage id="project.access.change" />
                </Button>
                {workspace.permissions.includes('invitations.manage') && (
                  <Button working={invite.isLoading} onClick={begin('invite', invite)}>
                    <FormattedMessage id="project.invite" />
                  </Button>
                )}
              </div>
            )}
          </div>
        </MarginPart>
        <People workspace={workspace} project={project} />
      </Area>
      {manages && add.show({ workspace, project, open: open === 'add', onClose })}
      {manages && access.show({ workspace, project, open: open === 'access', onClose })}
      {manages && invite.show({ workspaceId: workspace.id, project, open: open === 'invite', onClose })}
    </>
  )
}

function People({ workspace, project }: Props) {
  const client = useQueryClient()
  const navigate = useNavigate()
  const { data: people } = useSuspenseQuery(queries.projectPeople(workspace.id, project.id))
  const { data: me } = useSuspenseQuery(queries.me)
  const path = (person: string) => ({ path: { workspace_id: workspace.id, id: project.id, user_id: person } })
  const change = useMutation({
    /** Without a role somebody has only what an open project gives to everybody. */
    mutationFn: ({ person, role }: { person: ProjectPersonItem; role: ProjectRole | null }) =>
      role
        ? ask('PUT /workspaces/{workspace_id}/projects/{id}/members/{user_id}', { ...path(person.id), body: { role } })
        : ask('DELETE /workspaces/{workspace_id}/projects/{id}/members/{user_id}', path(person.id)),
    onSuccess: async (_, { person, role }) => {
      const { id, name, own_role } = person
      if (id === me.id && !role && project.visibility === 'private') {
        await navigate({ to: '/w/$slug/projects', params: { slug: workspace.slug } })
        client.removeQueries({ queryKey: queries.project(workspace.id, project.id).queryKey })
        await client.invalidateQueries({ queryKey: queries.projects(workspace.id).queryKey })
        return say(<FormattedMessage id="project.left" values={{ name: project.name }} />)
      }
      await client.invalidateQueries({ queryKey: queries.workspace(workspace.id).queryKey })
      keepFocus(`[data-person="${id}"]`)
      const undo = { name: <FormattedMessage id="action.undo" />, run: () => change.mutate({ person: { ...person, own_role: role }, role: own_role }) }
      const text = role ? <FormattedMessage id={`project.now.${role}`} values={{ name }} /> : <FormattedMessage id="project.person.removed" values={{ name }} />
      // Whoever left cannot let themselves in again.
      say(text, id === me.id ? undefined : undo)
    },
  })
  const sorted = people.toSorted((a, b) => a.name.localeCompare(b.name))
  return (
    <Glide>
      {projectRoles
        .filter(role => people.some(p => p.role === role))
        .map(role => (
          <MarginPart key={role} margin={<FormattedMessage id={`role.${role}`} />}>
            {sorted
              .filter(p => p.role === role)
              .map(p => (
                <Person key={p.id} person={p} picture={faceOf(workspace.id, p)} isMe={p.id === me.id} rights={rightsOverPerson(p, me.id, project)} onRole={role => change.mutate({ person: p, role })} />
              ))}
          </MarginPart>
        ))}
    </Glide>
  )
}

type PersonProps = { person: ProjectPersonItem; picture?: string; isMe: boolean; rights: ReturnType<typeof rightsOverPerson>; onRole: (role: ProjectRole | null) => void }

function Person({ person: { id, name, own_role }, picture, isMe, rights, onRole }: PersonProps) {
  const { formatMessage } = useIntl()
  return (
    <li className={rowClass} data-person-row data-glide={id}>
      <Face name={name} picture={picture} />
      <span className={wordsClass}>
        <span className={nameClass} title={name}>
          {isMe ? <FormattedMessage id="people.me" values={{ name }} /> : name}
        </span>
        {!own_role && (
          <span className={noteClass}>
            <FormattedMessage id="project.people.open" />
          </span>
        )}
      </span>
      {(rights.roles.length > 0 || rights.leave) && (
        <Menu
          name={name}
          align="end"
          trigger={
            <button type="button" className={rowButtonClass} aria-label={formatMessage({ id: 'people.change' }, { name })} data-person={id}>
              <Icon name="dots-three" />
            </button>
          }
        >
          {rights.roles.map(role => (
            <MenuItem key={role} icon="user" onPick={() => onRole(role)}>
              <FormattedMessage id={`project.make.${role}`} />
            </MenuItem>
          ))}
          {(rights.remove || rights.leave) && (
            <>
              {rights.roles.length > 0 && <MenuLine />}
              <MenuItem icon={rights.leave ? 'sign-out' : 'trash'} danger onPick={() => onRole(null)}>
                <FormattedMessage id={rights.leave ? 'project.leave' : 'project.people.remove'} />
              </MenuItem>
            </>
          )}
        </Menu>
      )}
    </li>
  )
}
