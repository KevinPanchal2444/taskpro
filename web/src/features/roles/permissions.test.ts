import { expect, test } from 'vitest'
import rules from '../../../../server/internal/access/permissions.json'
import en from '../../i18n/en.json'
import { basis, fixed, groupsOf, needs, onlyOwners, toggled } from './permissions'

const sorted = (list: readonly string[]) => list.toSorted()
const all = (scope: 'workspace' | 'project') => groupsOf(scope).flatMap(([, some]) => some)

test('the lists are those of the server', () => {
  for (const scope of ['workspace', 'project'] as const) {
    expect(sorted([...all(scope), ...(scope === 'workspace' ? onlyOwners : [])])).toEqual(sorted(rules.permissions.filter(p => p.scope === scope).map(p => p.name)))
    for (const [role, permissions] of Object.entries(fixed[scope])) expect([role, sorted(permissions)]).toEqual([role, sorted((rules[scope] as Record<string, string[]>)[role]!)])
    expect(Object.keys(fixed[scope])).toEqual(Object.keys(rules[scope]))
  }
  expect(needs).toEqual(Object.fromEntries(rules.permissions.flatMap(p => ('needs' in p ? [[p.name, p.needs]] : []))))
})

test('each permission and each group has a text', () => {
  for (const p of [...all('workspace'), ...all('project'), ...onlyOwners]) expect(en).toHaveProperty([`roles.can.${p}`])
  for (const scope of ['workspace', 'project'] as const) for (const [group] of groupsOf(scope)) expect(en).toHaveProperty([`roles.group.${group}`])
})

test('a tick brings what it needs, and takes along what needs it', () => {
  expect(toggled([basis.project], 'tasks.purge')).toEqual(['project.read', 'tasks.purge', 'tasks.edit'])
  expect(toggled(['project.read', 'tasks.edit'], 'tasks.delete')).toEqual(['project.read', 'tasks.edit', 'tasks.delete'])
  expect(toggled(['project.read', 'tasks.edit', 'tasks.delete', 'project.manage', 'tasks.create'], 'tasks.edit')).toEqual(['project.read', 'tasks.create'])
})
