import { expect, test } from 'vitest'
import { readAddresses } from './addresses'

test('addresses may be separated by commas, spaces and lines, and wrong ones are named', () => {
  expect(readAddresses(' nora@a.example, jon@\nTOM@a.example;nora@a.example  @a.example a@b')).toEqual({
    good: ['nora@a.example', 'tom@a.example'],
    wrong: ['jon@', '@a.example', 'a@b'],
  })
  expect(readAddresses(' ,\n')).toEqual({ good: [], wrong: [] })
})
