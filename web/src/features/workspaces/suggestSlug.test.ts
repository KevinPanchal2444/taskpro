import { expect, test } from 'vitest'
import { suggestSlug } from './suggestSlug'

test.each([
  ['Riverside depot', 'riverside-depot'],
  ['  Café & Söhne, Nr. 5! ', 'cafe-sohne-nr-5'],
  ['Αποθήκη', ''],
  [`${'a'.repeat(39)} b`, 'a'.repeat(39)],
])('%s becomes %s', (name, slug) => expect(suggestSlug(name)).toBe(slug))
