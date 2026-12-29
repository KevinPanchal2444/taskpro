import type { JSONContent } from '@tiptap/core'
import { DOMSerializer } from '@tiptap/pm/model'
import { tests as specification } from 'commonmark-spec'
import { JSDOM } from 'jsdom'
import { readdirSync, readFileSync } from 'node:fs'
import { describe, expect, test } from 'vitest'
import { open, schema } from './chance'
import { meaningOfDocument, meaningOfText } from './judge'
import { toDocument } from './read'
import { toMarkdown } from './write'

function expectUnchanged(markdown: string) {
  const document = open(markdown).toJSON() as JSONContent
  expect(meaningOfDocument(document), 'after opening').toEqual(meaningOfText(markdown))
  const saved = toMarkdown(document)
  expect(meaningOfText(saved), 'after saving').toEqual(meaningOfText(markdown))
  expect(toMarkdown(open(saved).toJSON()), 'second time').toBe(saved)
}

const samples = (file: string) => readFileSync(`../testdata/markdown/${file}`, 'utf8').split(/^=== /m).slice(1).map(sample => {
  const end = sample.indexOf('\n')
  return { name: sample.slice(0, end), text: sample.slice(end + 1) }
})

describe('opening and saving changes nothing', () => {
  test.each(samples('elements.txt'))('$name', ({ text }) => expectUnchanged(text))
  test.each(samples('attacks.txt'))('attack: $name', ({ text }) => expectUnchanged(text))
  test.each(specification)('CommonMark example $number', ({ markdown }) => expectUnchanged(markdown.replaceAll('→', '\t')))

  test('the documentation of every installed package', { timeout: 600_000 }, () => {
    const files = readdirSync('node_modules', { recursive: true, encoding: 'utf8' }).filter(f => /readme\.md$/i.test(f))
    expect(files.length).toBeGreaterThan(100)
    // The judge cuts non-breaking spaces at the end of a table's cell. The editor keeps them, as the standard says.
    for (const file of files) expectUnchanged(readFileSync(`node_modules/${file}`, 'utf8').replace(/\u00a0+(?= *\|)/g, ''))
  })

  test('nothing', () => expect(toMarkdown(toDocument(''))).toBe(''))
})

test.each(samples('attacks.txt'))('shown without harm: $name', ({ text }) => {
  const page = new JSDOM('').window.document
  const box = page.createElement('div')
  box.append(DOMSerializer.fromSchema(schema).serializeFragment(open(text).content, { document: page }))
  for (const element of box.querySelectorAll('*')) {
    expect(['P', 'A', 'SPAN', 'IMG', 'PRE', 'CODE', 'TABLE', 'COLGROUP', 'COL', 'TBODY', 'TR', 'TH', 'TD', 'BR']).toContain(element.tagName)
    for (const { name, value } of element.attributes) {
      expect(name).not.toMatch(/^on/)
      if (name === 'href') expect(value).toMatch(/^(https?|mailto|user|file):/i)
      if (name === 'src') expect(value).toMatch(/^file:/i)
    }
  }
})
