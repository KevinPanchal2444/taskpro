import { readFileSync } from 'node:fs'
import { expect, test } from 'vitest'

const read = (file: string) => readFileSync(new URL(file, import.meta.url), 'utf8')
const names = (css: string, found: RegExp) => [...new Set([...css.matchAll(found)].map(f => f[1]))].sort()

test('theme.css hands on every name of tokens.css, and no other', () => {
  const block = /@theme inline reference \{(.*?)\n\}/s.exec(read('theme.css'))![1]!
  expect(names(block, /var\((--[-\w]+)\)/g)).toEqual(names(read('tokens.css'), /^ +(--[-\w]+):/gm))
})
