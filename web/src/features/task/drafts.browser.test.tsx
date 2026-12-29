import { beforeEach, expect, test, vi } from 'vitest'
import { forget } from '../../api/kept'
import { dropDraft, dropOldDrafts, keepDraft, readDraft } from './drafts'

const draft = { text: 'Shut the valve', base: { version: 3, text: 'Shut' }, key: 'k' }
beforeEach(() => localStorage.clear())

test('a draft belongs to one person and one place', () => {
  keepDraft('ann', 'task:1', draft)
  expect(readDraft('ann', 'task:1')).toMatchObject(draft)
  expect([readDraft('bob', 'task:1'), readDraft('ann', 'comment:1')]).toEqual([undefined, undefined])
  dropDraft('ann', 'task:1')
  expect(readDraft('ann', 'task:1')).toBeUndefined()
})

test('signing out takes the drafts of that person, and a page that closes later brings none back', () => {
  keepDraft('eve', 'task:1', draft)
  keepDraft('bob', 'task:1', draft)
  forget('eve')
  keepDraft('eve', 'task:1', draft)
  expect(Object.keys(localStorage)).toEqual(['taskpro:bob:draft:task:1'])
})

test('after 30 days it goes, and nothing else does', () => {
  localStorage.setItem('other', 'x')
  localStorage.setItem('taskpro:ann:draft:broken', '{')
  keepDraft('ann', 'task:1', draft)
  dropOldDrafts(Date.now() + 29 * 86_400_000)
  expect(Object.keys(localStorage).sort()).toEqual(['other', 'taskpro:ann:draft:task:1'])
  dropOldDrafts(Date.now() + 31 * 86_400_000)
  expect(Object.keys(localStorage)).toEqual(['other'])
})

test('a browser that keeps nothing is no fault', () => {
  vi.spyOn(Storage.prototype, 'setItem').mockImplementation(() => {
    throw new DOMException('full', 'QuotaExceededError')
  })
  expect(() => keepDraft('ann', 'task:1', draft)).not.toThrow()
  vi.restoreAllMocks()
})
