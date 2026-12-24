import { expect, test } from 'vitest'
import { readAddresses } from './addresses'

test('addresses may be separated by commas, spaces and lines, and wrong ones are named', () => {
  expect(readAddresses(' nora@a.example, jon@\nTOM@a.example;nora@a.example  @a.example a@b')).toEqual({
    good: ['nora@a.example', 'tom@a.example'],
    wrong: ['jon@', '@a.example', 'a@b'],
  })
  // As mail programs copy them. A name with a comma is no two addresses, and one that stands before a name is not lost.
  expect(readAddresses('<nora@a.example>; Eve Ray <eve@a.example>, "Ray, Tom" <tom@a.example>\njon@a.example Ida <ida@a.example> Ben <ben@')).toEqual({
    good: ['nora@a.example', 'eve@a.example', 'tom@a.example', 'jon@a.example', 'ida@a.example'],
    wrong: ['ben', '<ben@'],
  })
  expect(readAddresses(' ,\n')).toEqual({ good: [], wrong: [] })
})
