import type { AuditEntry, CustomRole } from '../../api/gen/types'

/** What one entry says: the name of a text, and what is filled into it. `role`, `old` and `now` of a role are still names of roles. */
export type Sentence = { id: `audit.says.${Said}`; values?: Record<string, string | number | undefined>; roles?: Record<string, Given>; permissions?: string[] }
export type Given = { role?: string | null; custom_role?: CustomRole | null }

const plain = {
  'workspace.deleted': 'workspace.deleted',
  'workspace.restored': 'workspace.restored',
  'invitation.cancelled': 'invitation.cancelled',
  'project.created': 'project.created',
  'project.archived': 'project.archived',
  'project.unarchived': 'project.unarchived',
  'project.deleted': 'project.deleted',
  'project.restored': 'project.restored',
  'project.joined': 'project.joined',
  'token.created': 'token.created',
  'token.revoked': 'token.revoked',
} as const

type Said =
  | keyof typeof plain
  | `workspace.${'name' | 'slug' | 'projects' | 'tokens' | 'updated'}`
  | `member.${'created' | 'invitation' | 'provider' | 'role' | 'left' | 'removed'}`
  | `invitation.${'workspace' | 'project'}`
  | `project.${'name' | 'visibility' | 'default_role' | 'description' | 'updated'}`
  | `project.member.${'added' | 'role' | 'left' | 'removed'}`
  | `task.purged${'' | '.hidden'}`
  | `webhook.${'created' | 'updated' | 'deleted' | 'tested'}`
  | `role.${'created' | 'renamed' | 'added' | 'removed' | 'deleted' | 'replaced'}`
  | `import.${'started' | 'finished' | 'failed' | 'cancelled'}`
  | `export.${'project' | 'workspace' | 'audit'}`
  | 'other'

type Data = Given & {
  changes?: { [field in 'name' | 'slug' | 'visibility']?: [string, string] } & { [field in 'members_create_projects' | 'members_create_tokens']?: [boolean, boolean] } & {
    default_role?: [string, string]
    role?: [string, string]
    custom_role?: [CustomRole | null, CustomRole | null]
  }
  description_changed?: boolean
  how?: string
  left?: boolean
  key?: string
  host?: string
  name?: string
  old_name?: string
  added?: string[]
  removed?: string[]
  permissions?: string[]
  moved_to?: Given
  source?: string
  state?: string
  created?: number
  changed?: number
  left_out?: number
  what?: string
}

const isOneOf = <T extends string>(all: readonly T[], one?: string): one is T => all.includes(one as T)

/** One entry can hold several changes, and each is a sentence of its own. What a later server writes still says that there was something. */
export function sentencesOf({ kind, data, project }: Pick<AuditEntry, 'kind' | 'data' | 'project'>): Sentence[] {
  const d = (data ?? {}) as Data
  const { changes = {} } = d
  const say = (id: Said, values?: Sentence['values'], more?: Omit<Sentence, 'id' | 'values'>): Sentence => ({ id: `audit.says.${id}`, values, ...more })
  const both = (change: readonly [unknown, unknown] | undefined, id: Said) => (change ? [say(id, { old: String(change[0]), now: String(change[1]) })] : [])
  const orElse = (all: Sentence[], id: Said) => (all.length ? all : [say(id)])
  const given = { role: d.role, custom_role: d.custom_role }
  const [oldRole, newRole] = ([0, 1] as const).map(at => ({ role: changes.role?.[at], custom_role: changes.custom_role?.[at] })) as [Given, Given]
  const other = [say('other', { kind })]
  if (kind in plain) return [say(plain[kind as keyof typeof plain])]
  const [area, what] = kind.split('.') as [string, string]
  switch (kind) {
    case 'workspace.updated':
      return orElse([...both(changes.name, 'workspace.name'), ...both(changes.slug, 'workspace.slug'), ...both(changes.members_create_projects, 'workspace.projects'), ...both(changes.members_create_tokens, 'workspace.tokens')], 'workspace.updated')
    case 'member.joined':
      return [say(`member.${isOneOf(['created', 'provider'] as const, d.how) ? d.how : 'invitation'}`, undefined, { roles: { role: given } })]
    case 'member.role_changed':
      return [say('member.role', undefined, { roles: { old: oldRole, now: newRole } })]
    case 'member.removed':
      return [say(d.left ? 'member.left' : 'member.removed')]
    case 'invitation.created':
      return [say(project ? 'invitation.project' : 'invitation.workspace', undefined, { roles: { role: given } })]
    case 'project.updated':
      return orElse(
        [
          ...both(changes.name, 'project.name'),
          ...both(changes.visibility, 'project.visibility'),
          ...(changes.default_role ? [say('project.default_role', undefined, { roles: { old: { role: changes.default_role[0] }, now: { role: changes.default_role[1] } } })] : []),
          ...(d.description_changed ? [say('project.description')] : []),
        ],
        'project.updated',
      )
    case 'project.member_added':
      return [say('project.member.added', undefined, { roles: { role: given } })]
    case 'project.member_changed':
      return [say('project.member.role', undefined, { roles: { old: oldRole, now: newRole } })]
    case 'project.member_removed':
      return [say(d.left ? 'project.member.left' : 'project.member.removed')]
    case 'task.purged':
      return [d.key ? say('task.purged', { key: d.key }) : say('task.purged.hidden')]
    case 'role.created':
      return [say('role.created', { name: d.name }, { permissions: d.permissions })]
    case 'role.updated':
      return orElse(
        [
          ...(d.old_name ? [say('role.renamed', { old: d.old_name, name: d.name })] : []),
          ...(d.added?.length ? [say('role.added', { name: d.name }, { permissions: d.added })] : []),
          ...(d.removed?.length ? [say('role.removed', { name: d.name }, { permissions: d.removed })] : []),
        ],
        'other',
      )
    case 'role.deleted':
      return [say(d.moved_to ? 'role.replaced' : 'role.deleted', { name: d.name }, d.moved_to && { roles: { role: d.moved_to } })]
    case 'import.started':
      return [say('import.started', { source: d.source })]
    case 'import.finished':
      return [say(`import.${isOneOf(['failed', 'cancelled'] as const, d.state) ? d.state : 'finished'}`, { created: d.created, changed: d.changed, left: d.left_out })]
  }
  if (area === 'webhook' && isOneOf(['created', 'updated', 'deleted', 'tested'] as const, what)) return [say(`webhook.${what}`, { host: d.host })]
  if (kind === 'export.created' && isOneOf(['project', 'workspace', 'audit'] as const, d.what)) return [say(`export.${d.what}`)]
  return other
}
