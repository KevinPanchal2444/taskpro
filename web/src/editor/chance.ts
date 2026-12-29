// Texts and documents put together by chance, for the tests.
import { getSchema, type JSONContent } from '@tiptap/core'
import { expect, test } from 'vitest'
import { extensions } from './extensions'
import { meaningOfDocument, meaningOfText } from './judge'
import { toDocument } from './read'
import { toMarkdown } from './write'

export const schema = getSchema(extensions)

/** Opens a text in the editor: the document must be one that the editor accepts. */
export function open(markdown: string) {
  const node = schema.nodeFromJSON(toDocument(markdown))
  node.check()
  return node
}

/** Each part takes texts of its own; the same ones in every run, so that a fault can be repeated. Four files run at the same time. */
export function byChance(part: number) {
  test('2,500 texts', { timeout: 300_000 }, () => {
    const c = chance(part)
    for (let i = 0; i < 2_500; i++) {
      const text = anyText(c), shown = meaningOfDocument(open(text).toJSON()), saved = toMarkdown(open(text).toJSON())
      const where = `text ${i}: ${JSON.stringify(text)}`
      // Readers disagree about marks that are not closed, so before saving only the editor is asked. After saving all must agree.
      expect(meaningOfText(saved), where).toEqual(shown)
      expect(meaningOfDocument(open(saved).toJSON()), where).toEqual(shown)
      expect(toMarkdown(open(saved).toJSON()), where).toBe(saved)
    }
  })

  test('2,500 documents', { timeout: 300_000 }, () => {
    const c = chance(part + 100)
    for (let i = 0; i < 2_500; i++) {
      const node = schema.nodeFromJSON({ type: 'doc', content: times(1 + c.below(3), () => anyBlock(c, 0)) })
      node.check()
      const document = node.toJSON() as JSONContent, saved = toMarkdown(document)
      const where = `document ${i}: ${JSON.stringify(document)}`
      expect(meaningOfText(saved), where).toEqual(meaningOfDocument(document))
      expect(meaningOfDocument(open(saved).toJSON()), where).toEqual(meaningOfDocument(document))
      expect(toMarkdown(open(saved).toJSON()), where).toBe(saved)
    }
  })
}

// The same sequence in every run, so that a fault can be repeated.
function chance(seed: number) {
  let state = seed
  const next = () => { state = (state * 48271) % 2147483647; return state / 2147483647 }
  return { below: (n: number) => Math.floor(next() * n), pick: <T>(list: readonly T[]): T => list[Math.floor(next() * list.length)]! }
}
type Chance = ReturnType<typeof chance>
const times = <T>(n: number, make: () => T): T[] => Array.from({ length: n }, make)

// Without emoji: beside bold text without a space, readers disagree about them.
const words = ['a', 'word', 'snake_case', '*', '**', '_', '`', '``', '~', '~~', '[', ']', '](x)', '![', '(', '<b>', '<!--', '&amp;', '&', '&#35;', '1.', '1)', '#', '##', '-', '+', '>', '|', '\\', '!',
  'https://a.b/_c_', '<https://a.b>', 'www.x.de', 'x@y.de', 'مرحبا', '重要', 'ß', '---', '===', '```', '[ ]', '[x]', '"', ':', '$', ' ', ' ', ' ', ' ', '  ', '\t']

function anyInline(c: Chance, breaks = true): JSONContent[] {
  const marks = () => [
    ...(c.below(4) ? [] : [{ type: 'bold' }]), ...(c.below(4) ? [] : [{ type: 'italic' }]), ...(c.below(6) ? [] : [{ type: 'strike' }]),
    ...(c.below(8) ? [] : [{ type: 'link', attrs: { href: c.pick(['https://a.b/_c_(d)', 'user:1', 'https://a.b/ä b', 'mailto:x@y.de']), title: c.pick([null, 'a "b" \'c\'']) } }]),
  ]
  const content = times(1 + c.below(6), (): JSONContent => {
    switch (c.below(breaks ? 14 : 12)) {
      case 0: return { type: 'image', attrs: { src: 'file:1', alt: c.pick(['', 'a [b] *c*']), title: null }, marks: marks() }
      case 1: return { type: 'mention', attrs: { user: '0198' }, marks: marks().filter(m => m.type !== 'link') }
      case 2: return { type: 'text', text: c.pick(['x', '`', ' a`b ', '``', '*x*', 'a|b', '\\', '<b>']), marks: [...marks(), { type: 'code' }] }
      case 12: return { type: 'hardBreak', attrs: { soft: true }, marks: marks() }
      case 13: return { type: 'hardBreak', attrs: { soft: false }, marks: marks() }
      default: return { type: 'text', text: times(1 + c.below(4), () => c.pick(words)).join(''), marks: marks() }
    }
  })
  return content
}

/** A text as somebody might type it who does not know Markdown. */
function anyText(c: Chance): string {
  const starts = ['', '', '', '- ', '1. ', '> ', '# ', '    ', '  ', '- [ ] ', '| ', '```', '***', '|--|--|', '\t']
  const wraps = ['', '', '**', '*', '_', '~~', '`', '***']
  const piece = () => { const wrap = c.pick(wraps); return wrap + times(1 + c.below(3), () => c.pick(words)).join('') + wrap }
  return times(1 + c.below(5), () => c.pick(starts) + times(1 + c.below(4), piece).join(c.pick(['', ' ']))).join(c.pick(['\n', '\n\n']))
}

function anyBlock(c: Chance, depth: number): JSONContent {
  const paragraph = (): JSONContent => ({ type: 'paragraph', content: anyInline(c) })
  const inside = () => times(1 + c.below(3), () => anyBlock(c, depth + 1))
  switch (depth > 2 ? 0 : c.below(9)) {
    case 1: {
      const level = 1 + c.below(6)
      const content = anyInline(c, level < 3)
      return { type: 'heading', attrs: { level }, content: JSON.stringify(content).includes('|') ? content.filter(n => n.type !== 'hardBreak') : content }
    }
    case 2: return { type: 'blockquote', content: inside() }
    case 3: return { type: 'codeBlock', attrs: { language: c.pick([null, 'js', 'c++']) }, content: [{ type: 'text', text: c.pick(['x', '```', '~~~\n````', '  a\n\n\tb', '<b>&amp;']) }] }
    case 4: return { type: 'horizontalRule' }
    case 5: return { type: 'bulletList', content: times(1 + c.below(3), () => ({ type: 'listItem', content: inside() })) }
    case 6: return { type: 'orderedList', attrs: { start: c.pick([1, 1, 7]) }, content: times(1 + c.below(3), () => ({ type: 'listItem', content: inside() })) }
    case 7: return { type: 'bulletList', content: times(1 + c.below(3), () => ({ type: 'listItem', attrs: { checked: c.pick([true, false]) }, content: [{ type: 'paragraph', content: [{ type: 'text', text: 'x' }, ...anyInline(c)] }] })) }
    case 8: {
      const align = times(1 + c.below(3), () => c.pick([null, 'left', 'center', 'right']))
      return { type: 'table', content: times(1 + c.below(3), () => 0).map((_, row) => ({ type: 'tableRow', content: align.map(a => ({ type: row ? 'tableCell' : 'tableHeader', attrs: { align: a }, content: [{ type: 'paragraph', content: anyInline(c, false) }] })) })) }
    }
    default: return paragraph()
  }
}
