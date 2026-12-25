import { expect, test } from 'vitest'
import { rankBetween } from './rank'

test.each([
  ['', undefined],
  ['V', undefined],
  ['zzz', undefined],
  ['', '1'],
  ['', '0001'],
  ['V', 'W'],
  ['V', 'V1'],
  ['V', 'V01'],
  ['1z', '2'],
  ['A', 'a'],
])('between "%s" and "%s"', (above, below) => {
  const rank = rankBetween(above, below)
  expect(rank > above).toBe(true)
  expect(below === undefined || rank < below).toBe(true)
})

test('between two equal ones there is no place', () => {
  expect(rankBetween('V', 'V')).toBe('V')
})
