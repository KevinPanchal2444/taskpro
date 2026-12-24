import { expect, test } from 'vitest'
import { rightsOver, type Role } from './rights'

const admin = ['members.read', 'members.manage']
const owner = [...admin, 'owners.manage']

test.each<[string, string[], string, Role, Role[], boolean]>([
  ['an owner over an admin', owner, 'tom', 'admin', ['owner', 'member', 'guest'], true],
  ['an owner over another owner', owner, 'tom', 'owner', ['admin'], false],
  ['an owner over themselves', owner, 'me', 'owner', [], false],
  ['an admin over an owner', admin, 'tom', 'owner', [], false],
  ['an admin over a member', admin, 'tom', 'member', ['admin', 'guest'], true],
  ['an admin over themselves', admin, 'me', 'admin', [], false],
  ['a member over a guest', ['members.read'], 'tom', 'guest', [], false],
])('%s', (_, permissions, id, role, roles, remove) => {
  expect(rightsOver({ id, role }, 'me', { permissions })).toEqual({ roles, remove })
})
