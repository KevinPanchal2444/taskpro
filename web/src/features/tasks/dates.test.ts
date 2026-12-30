import { expect, test } from 'vitest'
import { addDays, daysBetween, isDay, nextMonday } from './dates'

test('days are counted across the end of a year and across the change of the clocks', () => {
  expect(addDays('2026-12-31', 1)).toBe('2027-01-01')
  expect(daysBetween('2026-03-28', '2026-03-30')).toBe(2)
  expect(daysBetween('2026-10-24', '2026-10-26')).toBe(2)
})

test('next Monday is never today', () => {
  expect(['2026-12-21', '2026-12-23', '2026-12-27'].map(nextMonday)).toEqual(['2026-12-28', '2026-12-28', '2026-12-28'])
})

test('a day in an address must exist', () => {
  expect(['2028-02-29', '2027-02-29', '2027-13-01', '2027-1-1', 'today', 20270101, undefined].map(isDay)).toEqual([true, false, false, false, false, false, false])
})
