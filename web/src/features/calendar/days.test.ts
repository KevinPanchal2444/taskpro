import { expect, test } from 'vitest'
import { askCalendar, daysOf, stepFrom } from './days'

test('a month is shown in whole weeks that begin on Monday', () => {
  const ends = (day: string, span?: 'week') => [daysOf(day, span)[0], daysOf(day, span).at(-1), daysOf(day, span).length]
  expect(ends('2027-01-20')).toEqual(['2026-12-28', '2027-01-31', 35])
  expect(ends('2027-02-28')).toEqual(['2027-02-01', '2027-02-28', 28]) // Monday to Sunday, not a week more
  expect(ends('2027-05-01')).toEqual(['2027-04-26', '2027-06-06', 42])
  expect(ends('2027-01-03', 'week')).toEqual(['2026-12-28', '2027-01-03', 7])
  expect(ends('2027-01-04', 'week')).toEqual(['2027-01-04', '2027-01-10', 7])
})

test('one step goes to the next month, also from its last day', () => {
  expect(stepFrom('2027-01-31', 1)).toBe('2027-02-01')
  expect(stepFrom('2027-03-31', -1)).toBe('2027-02-01')
  expect(stepFrom('2026-12-31', 1)).toBe('2027-01-01')
  expect(stepFrom('2027-01-01', -1, 'week')).toBe('2026-12-25')
})

test('the conditions of the address stay first, so that a wrong one is found', () => {
  const mine = { field: 'assignee', op: 'in', values: ['me'] }
  const { dated, undated } = askCalendar('p', { filter: [mine] }, '2027-02-10')
  expect(dated.filter).toEqual([mine, { field: 'project', op: 'in', values: ['p'] }, { field: 'due_date', op: 'between', values: ['2027-02-01', '2027-02-28'] }])
  expect(undated.filter?.[0]).toEqual(mine)
})
