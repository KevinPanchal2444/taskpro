import { renderToStaticMarkup } from 'react-dom/server'
import { expect, test } from 'vitest'
import { Reader } from './Reader'
import { isTooMuch } from './read'

const read = (text: string) => renderToStaticMarkup(<Reader text={text} nameOf={() => undefined} taskLink={() => null} picture={() => null} fileLink={() => null} />)

// Whoever may write a comment could otherwise stop the browser of everybody who opens the task.
test.each([
  ['quotes', '>'.repeat(50_000)],
  ['lists', '- '.repeat(4_000)],
  ['numbers', '1. '.repeat(4_000)],
  ['both', '> - '.repeat(2_000)],
  ['many lines of 49 quotes', `${'>'.repeat(49)}a\n\n`.repeat(1_000)],
  ['stars without a pair', '*a_ '.repeat(12_000)],
  ['stars on lines that begin nothing new', '2. *a_ *a_ *a_\n'.repeat(3_000)],
])('%s are shown as they were typed', (_, text) => {
  expect(isTooMuch(text)).toBe(true)
  expect(read(`${text}x`)).toContain('whitespace-pre-wrap')
})

test('ordinary long texts are drawn', () => {
  for (const text of ['- **one** _two_\n'.repeat(3_000), '> > a\n'.repeat(3_000), 'some_long_name = other_name\n'.repeat(500), '# a\n\n**b** and *c*\n\n'.repeat(2_000), '1. a\n   - b\n     - c\n'.repeat(1_000)])
    expect(isTooMuch(text), text.slice(0, 20)).toBe(false)
})

test('what looks like the address of a link, but belongs to none, can be read', () => {
  expect(read('[Mon]: closed\n[Tue]: 8-12')).toMatch(/\[Mon\]: closed.*\[Tue\]: 8-12/s)
  expect(read('See [the plan][1].\n\n[1]: https://x.test')).not.toContain('[1]')
})
