import { renderToStaticMarkup } from 'react-dom/server'
import { IntlProvider } from 'react-intl'
import { expect, test } from 'vitest'
import events from '../../../../server/internal/feed/testdata/events.txt?raw'
import type { AuditEntry } from '../../api/gen/types'
import en from '../../i18n/en.json'
import { Says } from './Says'
import { areas, queryOf, readFilter } from './filters'
import { sentencesOf } from './sentences'

/** Every kind of event with an example of its data, as the server writes them down. */
const kinds = events
  .split('\n')
  .map(line => line.split(' | '))
  .filter(([, , audited]) => audited === 'yes')
  .map(([kind, , , , data]) => ({ kind: kind!, data: JSON.parse(data!) as Record<string, unknown> }))

const entry = (kind: string, data: unknown): AuditEntry => ({
  seq: 1, at: '2027-01-01T10:00:00Z', kind, data, via: 'web', address: '', task_id: null, subject_id: null,
  actor: { id: '1', name: 'Ann' }, person: { id: '2', name: 'Bob' }, project: { id: '3', key: 'OPS', name: 'Operations' },
}) // prettier-ignore
const faults: string[] = []
const read = (e: AuditEntry) =>
  sentencesOf(e).map(sentence => {
    const markup = renderToStaticMarkup(
      <IntlProvider locale="en" messages={en} onError={fault => faults.push(String(fault))}>
        <Says sentence={sentence} entry={e} />
      </IntlProvider>,
    )
    return new DOMParser().parseFromString(markup, 'text/html').body.textContent
  })

test('every kind in the log has words, a filter, and nothing is missing in them', () => {
  expect(kinds.length).toBeGreaterThan(25)
  const said = kinds.map(({ kind, data }) => [kind, read(entry(kind, data))] as const)
  expect(said.filter(([, all]) => !all.length || all.some(s => /no words|undefined|null|[{}]/.test(s)))).toEqual([])
  expect(faults).toEqual([])
  expect(kinds.filter(({ kind }) => !areas.some(a => kind.startsWith(`${a}.`)))).toEqual([])
  // Ann did it in each of them, except what somebody does for themselves.
  expect(said.filter(([, all]) => !all.every(s => s.includes('Ann'))).map(([kind]) => kind)).toEqual(['member.joined', 'member.removed', 'project.member_removed'])
})

test.each<[string, unknown, string[]]>([
  ['member.role_changed', { changes: { role: ['guest', 'member'] } }, ['Ann changed the role of Bob from “Guest” to “Member”']],
  ['member.role_changed', { changes: { role: ['member', 'member'], custom_role: [null, { id: '4', name: 'Personnel' }] } }, ['Ann changed the role of Bob from “Member” to “Personnel”']],
  ['member.removed', { left: false }, ['Ann removed Bob from the workspace']],
  ['workspace.updated', { changes: { name: ['A', 'B'], members_create_tokens: [true, false] } }, ['Ann renamed the workspace from “A” to “B”', 'Ann no longer allows all members to make access tokens']],
  ['project.updated', { changes: { visibility: ['private', 'workspace'] } }, ['Ann opened the project Operations to the whole workspace']],
  ['role.deleted', { scope: 'workspace', name: 'Checker', moved_to: null }, ['Ann deleted the role “Checker”, which nobody had']],
  ['role.deleted', { scope: 'workspace', name: 'Checker', moved_to: { role: 'member', custom_role: { id: '4', name: 'Personnel' } } }, ['Ann deleted the role “Checker”. Whoever had it has the role “Personnel” now.']],
  ['role.updated', { scope: 'project', name: 'Checker', added: ['tasks.create', 'later.thing'], removed: ['tasks.purge'] }, ['Ann changed the role “Checker”. It also allows now: Create tasks and later.thing.', 'Ann changed the role “Checker”. It no longer allows: Delete tasks in the bin for good.']],
  ['import.finished', { state: 'failed', created: 3, changed: 0, left_out: 1 }, ['An import of Ann failed: 3 new, 0 changed, 1 left out']],
  // The server leaves out the key if the reader cannot know the project.
  ['task.purged', {}, ['Ann deleted a task in Operations for good']],
  ['role.vanished', {}, ['Ann did something for which this page has no words: role.vanished']],
])('%s %j', (kind, data, sentences) => expect(read(entry(kind, data))).toEqual(sentences))

test('who and where are told even if their names are not', () => {
  expect(read({ ...entry('project.member_added', { role: 'viewer' }), actor: null, person: { id: '2', name: null }, project: { id: '3', key: null, name: null } })).toEqual(['The server added Somebody to a project that you cannot see with the role “Viewer”'])
})

test('both days of the filter belong to it, and nonsense in the address counts for nothing', () => {
  const { since, until } = queryOf({ from: '2027-01-31', to: '2027-01-31' })
  expect([new Date(since!), new Date(until!)]).toEqual([new Date(2027, 0, 31), new Date(2027, 1, 1)])
  expect(queryOf({ to: '9999-12-31' })).toEqual({}) // there is no day after it
  expect(readFilter({ person: 'x', kind: 'nothing', from: '2027-02-30', to: 7 })).toEqual({})
  expect(readFilter({ kind: 'role', to: '2027-02-28' })).toEqual({ kind: 'role', to: '2027-02-28' })
})
