import { expect, test } from 'vitest'
import type { RoleItem, WorkspaceBody } from '../../api/gen/types'
import { rightsOver, type Role } from './rights'

const admin = ['members.read', 'members.manage', 'audit.read']
const owner = [...admin, 'owners.manage']
const personnel = ['members.read', 'members.manage']

const own = (id: string, scope: RoleItem['scope'], permissions: string[]): RoleItem => ({ id, scope, name: id, permissions, people: 1, projects: 0, may_change: true })
const custom = [own('reader', 'workspace', ['members.read']), own('auditor', 'workspace', ['audit.read']), own('requester', 'project', ['project.read'])]
const names = ({ roles, custom, remove }: ReturnType<typeof rightsOver>) => ({ roles, custom: custom.map(r => r.id), remove })

test.each<[string, string[], WorkspaceBody['role'], string, Role, Role[], string[], boolean]>([
  ['an owner over an admin', owner, 'owner', 'tom', 'admin', ['owner', 'member', 'guest'], ['reader', 'auditor'], true],
  ['an owner over another owner', owner, 'owner', 'tom', 'owner', ['admin'], [], false],
  ['an owner over themselves', owner, 'owner', 'me', 'owner', [], [], false],
  ['an admin over an owner', admin, 'admin', 'tom', 'owner', [], [], false],
  ['an admin over a member', admin, 'admin', 'tom', 'member', ['admin', 'guest'], ['reader', 'auditor'], true],
  ['an admin over themselves', admin, 'admin', 'me', 'admin', [], [], false],
  ['a member over a guest', ['members.read'], 'member', 'tom', 'guest', [], [], false],
  // Somebody with a role of the workspace's own gives nothing that they do not have.
  ['personnel over a member', personnel, 'member', 'tom', 'member', ['guest'], ['reader'], true],
  ['personnel over an admin', personnel, 'member', 'tom', 'admin', [], [], false],
])('%s', (_, permissions, mine, id, role, roles, given, remove) => {
  expect(names(rightsOver({ id, role, custom_role: null }, 'me', { permissions, role: mine }, custom))).toEqual({ roles, custom: given, remove })
})

test('somebody who has a role of the workspace’s own', () => {
  const over = (id: string, permissions: string[], role: WorkspaceBody['role']) => names(rightsOver({ id: 'tom', role: 'member', custom_role: { id, name: id } }, 'me', { permissions, role }, custom))
  expect(over('reader', admin, 'admin')).toEqual({ roles: ['admin', 'member', 'guest'], custom: ['auditor'], remove: true })
  expect(over('reader', personnel, 'member')).toEqual({ roles: ['member', 'guest'], custom: [], remove: true })
  expect(over('auditor', personnel, 'member')).toEqual({ roles: [], custom: [], remove: false })
  // Until the roles are loaded nobody knows what it allows.
  expect(over('unknown', admin, 'admin')).toEqual({ roles: [], custom: [], remove: false })
})
