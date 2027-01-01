import type { MemberItem, RoleItem, WorkspaceBody } from '../../api/gen/types'
import { isWithin, mayGive } from '../../api/roles'

export type Role = MemberItem['role']

/** What this page offers for a member. The server decides in any case. Whoever wants to change themselves leaves in the account, or asks an owner. */
export function rightsOver(member: Pick<MemberItem, 'id' | 'role' | 'custom_role'>, me: string, { role, permissions }: Pick<WorkspaceBody, 'permissions' | 'role'>, custom: RoleItem[]) {
  const nothing = { roles: [] as Role[], custom: [] as RoleItem[], remove: false }
  if (member.id === me) return nothing
  const owners = permissions.includes('owners.manage')
  // An owner becomes an admin first; the server knows no other way.
  if (member.role === 'owner') return { ...nothing, roles: owners ? (['admin'] as Role[]) : [] }
  // An admin has more than any role that a workspace makes itself can hold together with the right over people.
  const isAdmin = role === 'owner' || role === 'admin'
  const has = member.custom_role && custom.find(r => r.id === member.custom_role!.id)
  const isAbove = member.custom_role ? !has || !isWithin(has.permissions, permissions) : member.role === 'admin' && !isAdmin
  if (!permissions.includes('members.manage') || isAbove) return nothing
  const all: Role[] = [...(owners ? (['owner'] as const) : []), ...(isAdmin ? (['admin'] as const) : []), 'member', 'guest']
  return { roles: all.filter(r => member.custom_role || r !== member.role), custom: mayGive(custom, 'workspace', permissions).filter(r => r.id !== member.custom_role?.id), remove: true }
}
