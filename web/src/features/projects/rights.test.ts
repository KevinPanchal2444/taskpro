import { expect, test } from 'vitest'
import { mayArchive, maySettle } from './rights'
import { rightsOverAccess, rightsOverPerson } from './rightsOverPerson'

const project = (permissions: string[], role: 'manager' | 'contributor' = 'contributor', archived_at: string | null = null) => ({ permissions, role, archived_at })
const person = (id: string, own_role: 'manager' | 'viewer' | null, custom?: string) => ({ id, name: id, avatar: null, role: own_role ?? ('contributor' as const), own_role, custom_role: custom ? { id: custom, name: custom } : null })
const manager = project(['project.manage', 'project.members', 'project.delete'], 'manager')

test('only the managers of an archived project may bring it back', () => {
  expect(mayArchive(manager)).toBe(true)
  expect(mayArchive(project(['project.read'], 'manager', '2027-01-01'))).toBe(true)
  expect(mayArchive(project(['project.read'], 'contributor', '2027-01-01'))).toBe(false)
  expect(mayArchive(project(['project.read'], 'manager'))).toBe(false)
  expect(maySettle(project(['project.delete']))).toBe(true)
  expect(maySettle(project(['project.read']))).toBe(false)
})

test('what the page of the people offers', () => {
  const others = ['contributor', 'commenter', 'viewer']
  expect(rightsOverPerson(person('bob', 'manager'), 'ann', manager, [])).toEqual({ roles: others, custom: [], remove: true, leave: false })
  // They are here only because the project is open, so there is nothing to take away.
  expect(rightsOverPerson(person('bob', null), 'ann', manager, [])).toEqual({ roles: ['manager', 'commenter', 'viewer'], custom: [], remove: false, leave: false })
  expect(rightsOverPerson(person('bob', 'viewer'), 'ann', project([]), [])).toEqual({ roles: [], custom: [], remove: false, leave: false })
  expect(rightsOverPerson(person('ann', 'viewer'), 'ann', project([]), [])).toEqual({ roles: [], custom: [], remove: false, leave: true })
  expect(rightsOverPerson(person('ann', null), 'ann', manager, [])).toEqual({ roles: [], custom: [], remove: false, leave: false })
})

test('who may change who sees a project', () => {
  const open = { visibility: 'workspace', default_role: 'contributor' } as const
  const all = ['contributor', 'commenter', 'viewer']
  expect(rightsOverAccess({ ...manager, ...open })).toEqual({ any: true, visibility: true, roles: all })
  expect(rightsOverAccess({ ...manager, ...open, visibility: 'private' })).toMatchObject({ any: true, visibility: true })
  // Who has less than a manager neither opens a project nor closes it, and changes only what they have themselves.
  const host = { ...project(['project.read', 'project.members']), role: 'commenter' as const }
  expect(rightsOverAccess({ ...host, ...open })).toMatchObject({ any: false })
  expect(rightsOverAccess({ ...host, ...open, default_role: 'viewer' })).toEqual({ any: true, visibility: false, roles: ['commenter', 'viewer'] })
  expect(rightsOverAccess({ ...host, ...open, default_role: 'viewer', visibility: 'private' })).toMatchObject({ any: false })
  expect(rightsOverAccess({ ...project([], 'manager'), ...open })).toMatchObject({ any: false })
})

test('in an archived project people can only leave', () => {
  const archived = { ...manager, archived_at: '2027-01-01T00:00:00Z' }
  const nothing = { roles: [], custom: [], remove: false, leave: false }
  expect(rightsOverAccess({ ...archived, visibility: 'workspace', default_role: 'contributor' }).any).toBe(false)
  expect(rightsOverPerson(person('bob', 'viewer'), 'ann', archived, [])).toEqual(nothing)
  expect(rightsOverPerson(person('ann', 'manager'), 'ann', archived, [])).toEqual({ ...nothing, leave: true })
})

test('roles of the workspace’s own in a project', () => {
  const role = (id: string, scope: 'workspace' | 'project', permissions: string[]) => ({ id, scope, name: id, permissions, people: 0, projects: 0, may_change: true })
  const all = [role('requester', 'project', ['project.read']), role('deleter', 'project', ['project.read', 'tasks.purge']), role('auditor', 'workspace', ['project.read'])]
  const over = (who: ReturnType<typeof person>, { permissions, role }: ReturnType<typeof project>) => {
    const { custom, ...rest } = rightsOverPerson(who, 'ann', project(permissions, role), all)
    return { ...rest, custom: custom.map(r => r.id) }
  }
  // Ann has a role with the right over the people, which makes her no manager.
  const ann = project(['project.read', 'project.members'])
  expect(over(person('bob', 'viewer'), ann)).toEqual({ roles: ['contributor', 'commenter'], custom: ['requester'], remove: true, leave: false })
  expect(over(person('bob', 'manager'), ann)).toEqual({ roles: [], custom: [], remove: false, leave: false })
  expect(over(person('bob', 'viewer', 'requester'), ann)).toEqual({ roles: ['contributor', 'commenter', 'viewer'], custom: [], remove: true, leave: false })
  expect(over(person('bob', 'viewer', 'deleter'), ann)).toEqual({ roles: [], custom: [], remove: false, leave: false })
})
