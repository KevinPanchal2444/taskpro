import { expect, test } from 'vitest'
import { suggestKey } from './suggestKey'

test.each([
  ['Operations', 'OPE'],
  ['Blue Door kitchen', 'BDK'],
  ['Äpfel & Öl', 'AO'],
  ['2027 budget', 'B2'],
  ['X', 'X2'],
  ['Αθήνα', 'P2'],
  ['', 'P2'],
  ['one two three four five six seven', 'OTTFF'],
])('the key for "%s" is %s', (name, key) => {
  expect(suggestKey(name, [])).toBe(key)
  expect(key).toMatch(/^[A-Z][A-Z0-9]{1,9}$/)
})

test('a key that is taken gets a number', () => {
  expect(suggestKey('Operations', ['OPE'])).toBe('OPE2')
  expect(suggestKey('Operations', ['OPE', 'OPE2', 'OPE3'])).toBe('OPE4')
})
