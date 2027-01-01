// The same lists as in server/internal/access/permissions.json. A test compares them.

/** What an own role can hold, in the order of the page. */
export const groups = {
  workspace: {
    people: ['members.read', 'invitations.manage', 'members.manage', 'roles.manage'],
    projects: ['projects.create', 'projects.manage_open', 'projects.join'],
    words: ['views.own', 'labels.create', 'labels.manage', 'types.manage', 'fields.manage'],
    connections: ['imports.run', 'workspace.export', 'webhooks.manage', 'audit.read'],
    itself: ['workspace.read', 'workspace.manage'],
  },
  project: {
    tasks: ['project.read', 'tasks.create', 'tasks.edit', 'tasks.delete', 'tasks.purge'],
    talk: ['comments.write', 'files.write', 'comments.moderate'],
    project: ['project.members', 'project.manage', 'project.export', 'project.delete'],
  },
} as const

type Scope = keyof typeof groups
type Group = keyof (typeof groups)['workspace'] | keyof (typeof groups)['project']
export type Permission = { [S in Scope]: (typeof groups)[S][keyof (typeof groups)[S]] }[Scope] extends infer Lists ? (Lists extends readonly (infer P)[] ? P : never) : never
/** What only owners may do and no own role can hold. */
export const onlyOwners = ['owners.manage', 'workspace.delete'] as const
export type Known = Permission | (typeof onlyOwners)[number]

export const groupsOf = (scope: Scope) => Object.entries(groups[scope]) as unknown as [Group, readonly Permission[]][]
export const basis = { workspace: 'workspace.read', project: 'project.read' } as const

/** What makes no sense without another one. */
export const needs: Partial<Record<Permission, Permission>> = {
  'members.manage': 'members.read',
  'invitations.manage': 'members.read',
  'roles.manage': 'members.read',
  'tasks.delete': 'tasks.edit',
  'tasks.purge': 'tasks.edit',
  'project.manage': 'tasks.edit',
}

/** Ticks or unticks one, together with what it needs or what needs it. */
export function toggled(chosen: readonly Permission[], one: Permission): Permission[] {
  if (chosen.includes(one)) return chosen.filter(p => p !== one && needs[p] !== one)
  const need = needs[one]
  return [...chosen, one, ...(need && !chosen.includes(need) ? [need] : [])]
}

const member = ['workspace.read', 'members.read', 'views.own', 'labels.create'] as const
const admin = groupsOf('workspace').flatMap(([, some]) => some)
const commenter = ['project.read', 'comments.write', 'files.write'] as const
const contributor = [...commenter, 'tasks.create', 'tasks.edit', 'tasks.delete'] as const

/** What the fixed roles may do. A member may create projects as well if the workspace allows it. */
export const fixed = {
  workspace: { owner: [...admin, ...onlyOwners], admin, member, guest: ['workspace.read', 'views.own'] },
  project: { manager: groupsOf('project').flatMap(([, some]) => some), contributor, commenter, viewer: ['project.read'] },
} as const satisfies Record<Scope, Record<string, readonly Known[]>>
