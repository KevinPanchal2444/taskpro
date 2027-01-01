import { readFileSync } from 'node:fs'
import { expect, test } from 'vitest'
import { sideEffects } from '../../package.json'
import en from './en.json'
import { groupOf, groups } from './groups'
import { long } from './long'
import notes from './notes.json'

test('every text has a note, and every note a text', () => {
  expect(Object.keys(notes)).toEqual(Object.keys(en))
  expect(Object.values(notes).filter(note => !note)).toEqual([])
})

test('a text of several sentences ends with a full stop', () => {
  // What is filled in at the end brings its own.
  const open = Object.entries(en).filter(([, text]) => /[.?!] \p{Lu}/u.test(text) && !/[.?!}]$/.test(text))
  expect(open.map(([name]) => name)).toEqual([])
})

/** What looks like the name of a text in these is a permission or a kind of event. Their own tests look for the texts. */
const namesOfServer = ['/features/roles/permissions.ts', '/features/audit/sentences.ts']

test('every page imports the groups of texts that it uses', () => {
  const files = Object.fromEntries(Object.keys(import.meta.glob('../**/*.{ts,tsx}')).map(file => [new URL(file, 'file:///i18n/').pathname, readFileSync(new URL(file, import.meta.url), 'utf8')]))
  const targets = (from: string, how: RegExp) =>
    [...files[from]!.replace(/(import|export) type [^']*'[^']+'/g, '').matchAll(how)].flatMap(([, to]) => {
      const { pathname } = new URL(to!, `file://${from}`)
      return ['', '.ts', '.tsx', '/index.ts', '/index.tsx'].map(ending => pathname + ending).filter(file => files[file] !== undefined)
    })
  // What a page loads later belongs to it, except other pages.
  const pages = ['/main.tsx', ...targets('/routes/index.tsx', /import\('([^']+)'\)/g)]
  expect(pages.length).toBeGreaterThan(15)
  const missing = pages.flatMap(page => {
    const all = new Set([page])
    for (const file of all) for (const to of targets(file, /(?:from|import) ?\(?'(\.[^']+)'/g)) if (!pages.includes(to)) all.add(to)
    const used = [...all].filter(file => !file.startsWith('/i18n/') && !namesOfServer.includes(file)).flatMap(file => [...files[file]!.matchAll(/['"`]([a-z_]+\.[a-z_.]*)/g)].map(([, name]) => ({ file, name: name! })))
    const names = Object.keys(en)
    return used.filter(({ name }) => names.some(n => n.startsWith(name)) && groupOf(name) && !all.has(`/i18n/${groupOf(name)}.ts`)).map(({ file, name }) => `${page}: ${name} in ${file}`)
  })
  expect(missing).toEqual([])
})

test('the build keeps every group of texts', () => {
  // It leaves out an import without names unless package.json says that the file does something.
  expect(sideEffects).toEqual(expect.arrayContaining(Object.keys(groups).map(name => `./src/i18n/${name}.ts`)))
})

test('the test language makes words longer and keeps what is filled in', () => {
  const { formatMessage } = long
  expect(formatMessage({ id: 'action.try_again' })).toBe('Tryöö againöö')
  expect(formatMessage({ id: 'fault.id' }, { id: 'abc' })).toBe('Requestööö abc')
  const wait = (seconds: number) => formatMessage({ id: 'fault.too_many_requests' }, { seconds, minutes: 0 })
  expect([wait(1), wait(30)]).toEqual([expect.stringContaining(' 1 secondööö,'), expect.stringContaining(' 30 secondsööö,')])
})
