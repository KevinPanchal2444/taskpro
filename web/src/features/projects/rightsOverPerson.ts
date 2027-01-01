import type { ProjectBody, ProjectPersonItem, RoleItem } from '../../api/gen/types'
import { isWithin, mayGive } from '../../api/roles'
import { projectRoles, type ProjectRole, type Rights } from './rights'

/** Whether somebody may change who takes part. In an archived project people can only leave. */
export const managesPeople = ({ permissions, archived_at }: Rights) => permissions.includes('project.members') && !archived_at

/** What the page of the people offers for one of them. Everybody can leave, if the role is their own and not that of the open project. */
export function rightsOverPerson({ id, role, own_role, custom_role }: ProjectPersonItem, me: string, project: Rights, custom: RoleItem[]) {
  const { permissions, role: mine } = project
  const nothing = { roles: [] as ProjectRole[], custom: [] as RoleItem[], remove: false, leave: false }
  if (id === me) return { ...nothing, leave: own_role !== null }
  // `mine` is the highest role whose permissions this person all has, so they can give it and those below it.
  const upTo = projectRoles.slice(projectRoles.indexOf(mine))
  const has = custom_role && custom.find(r => r.id === custom_role.id)
  const isAbove = custom_role ? !has || !isWithin(has.permissions, permissions) : own_role !== null && !upTo.includes(own_role)
  if (!managesPeople(project) || isAbove) return nothing
  return { roles: upTo.filter(r => custom_role || r !== role), custom: mayGive(custom, 'project', permissions).filter(r => r.id !== custom_role?.id), remove: own_role !== null, leave: false }
}

/** What somebody may change about who sees a project. Opening and closing gives or takes what a manager has, and a default role gives and takes too. */
export function rightsOverAccess(project: Rights & Pick<ProjectBody, 'visibility' | 'default_role'>) {
  const { role, visibility, default_role } = project
  const mayGive = projectRoles.slice(projectRoles.indexOf(role)).filter(r => r !== 'manager')
  const sees = role === 'manager'
  return { any: managesPeople(project) && (sees || (visibility === 'workspace' && mayGive.includes(default_role))), visibility: sees, roles: mayGive }
}
