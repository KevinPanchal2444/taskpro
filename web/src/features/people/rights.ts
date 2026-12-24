import type { MemberItem, WorkspaceBody } from '../../api/gen/types'

export type Role = MemberItem['role']

/** What this page offers for a member. The server decides in any case. Whoever wants to change themselves leaves in the account, or asks an owner. */
export function rightsOver(member: Pick<MemberItem, 'id' | 'role'>, me: string, { permissions }: Pick<WorkspaceBody, 'permissions'>) {
  if (member.id === me) return { roles: [], remove: false }
  const owners = permissions.includes('owners.manage')
  // An owner becomes an admin first; the server knows no other way.
  if (member.role === 'owner') return { roles: owners ? (['admin'] as const) : [], remove: false }
  const manages = permissions.includes('members.manage')
  const all: Role[] = [...(owners ? (['owner'] as const) : []), ...(manages ? (['admin', 'member', 'guest'] as const) : [])]
  return { roles: all.filter(role => role !== member.role), remove: manages }
}
