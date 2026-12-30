import { expect, test } from 'vitest'
import { mayArchive, maySettle, rightsOverPerson } from './rights'

const project = (permissions: string[], role: 'manager' | 'contributor' = 'contributor', archived_at: string | null = null) => ({ permissions, role, archived_at })
const person = (id: string, own_role: 'manager' | 'viewer' | null) => ({ id, name: id, avatar: null, role: own_role ?? ('contributor' as const), own_role })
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
  expect(rightsOverPerson(person('bob', 'manager'), 'ann', manager)).toEqual({ roles: others, remove: true, leave: false })
  // They are here only because the project is open, so there is nothing to take away.
  expect(rightsOverPerson(person('bob', null), 'ann', manager)).toEqual({ roles: ['manager', 'commenter', 'viewer'], remove: false, leave: false })
  expect(rightsOverPerson(person('bob', 'viewer'), 'ann', project([]))).toEqual({ roles: [], remove: false, leave: false })
  expect(rightsOverPerson(person('ann', 'viewer'), 'ann', project([]))).toEqual({ roles: [], remove: false, leave: true })
  expect(rightsOverPerson(person('ann', null), 'ann', manager)).toEqual({ roles: [], remove: false, leave: false })
})
