import type { ProjectBody, ProjectPersonItem } from '../../api/gen/types'

type Rights = Pick<ProjectBody, 'permissions' | 'archived_at' | 'role'>

/** Nobody may change an archived project, but its managers may bring it back. The server decides in any case. */
export const mayArchive = ({ permissions, archived_at, role }: Rights) => permissions.includes('project.manage') || (!!archived_at && role === 'manager')

/** Whether the page "General" has something to do for this person. */
export const maySettle = (project: Rights) => mayArchive(project) || project.permissions.includes('project.delete')

export type ProjectRole = ProjectPersonItem['role']
export const projectRoles = ['manager', 'contributor', 'commenter', 'viewer'] as const

/** What the page of the people offers for one of them. Everybody can leave, if the role is their own and not that of the open project. */
export function rightsOverPerson({ id, role, own_role }: ProjectPersonItem, me: string, { permissions }: Rights) {
  if (id === me) return { roles: [], remove: false, leave: own_role !== null }
  const manages = permissions.includes('project.members')
  return { roles: manages ? projectRoles.filter(r => r !== role) : [], remove: manages && own_role !== null, leave: false }
}
