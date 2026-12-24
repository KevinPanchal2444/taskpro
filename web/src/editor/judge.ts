// Says what a text means, for the tests. It uses another reader than markdown.ts on purpose:
// with the same one, a mistake of that reader would confirm itself.
import type { JSONContent } from '@tiptap/core'
import MarkdownIt from 'markdown-it'

const reader = new MarkdownIt({ html: false, linkify: false, typographer: false })
reader.validateLink = () => true
reader.normalizeLink = url => url

type Piece = { text: string; looks: string[]; fixed?: string } // fixed: code or a picture, where every space counts

const hard = '⏎\n' // a line break that is wanted, unlike a new line that only wraps the text
const link = (href: unknown, title: unknown) => `a ${JSON.stringify([href, title || null])}`
const code = (info: string, text: string) => `code ${JSON.stringify([info.trim(), text])}`
const image = (src: unknown, alt: string, title: unknown) => JSON.stringify([src, alt.replace(/\s+/g, ' ').trim(), title || null])

/** One line for each block and each run of text with the same look. Two texts that mean the same give the same lines. */
export function meaningOfText(markdown: string): string[] {
  const lines: string[] = []
  let depth = 0
  for (const token of reader.parse(markdown.replace(/^\uFEFF/, ''), {})) {
    if (token.type.startsWith('paragraph') || /^(thead|tbody)/.test(token.type)) continue
    if (token.nesting < 0) depth--
    const at = '  '.repeat(depth)
    if (token.type === 'inline') lines.push(...runs(pieces(token.children ?? [])).map(run => at + run))
    else if (token.type === 'fence' || token.type === 'code_block') lines.push(at + code(reader.utils.unescapeAll(token.info), token.content.replace(/\n$/, '')))
    else if (token.nesting >= 0) lines.push(`${at}${token.tag} ${token.attrGet('start') ?? String(token.attrGet('style') ?? '').replace('text-align:', '')}`.trimEnd())
    if (token.nesting > 0) depth++
  }
  return lines
}

function pieces(tokens: ReturnType<typeof reader.parse>): Piece[] {
  const open: string[] = []
  return tokens.flatMap((token): Piece[] => {
    const looks = [...open]
    switch (token.type) {
      case 'softbreak': return [{ text: '\n', looks }]
      case 'hardbreak': return [{ text: hard, looks }]
      case 'code_inline': return [{ text: token.content, looks, fixed: 'code' }]
      case 'image': return [{ text: image(token.attrGet('src'), reader.renderer.renderInlineAsText(token.children ?? [], reader.options, {}), token.attrGet('title')), looks, fixed: 'image' }]
    }
    if (token.nesting > 0) open.push(token.tag === 'a' ? link(token.attrGet('href'), token.attrGet('title')) : token.tag)
    else if (token.nesting < 0) open.pop()
    else return [{ text: token.content, looks }]
    return []
  })
}

/** The same lines for a document of the editor. */
export function meaningOfDocument(node: JSONContent, depth = 0): string[] {
  const at = '  '.repeat(depth)
  const inside = (more: number) => (node.content ?? []).flatMap(child => meaningOfDocument(child, depth + more))
  const block = (name: string, detail: unknown = '') => [`${at}${name} ${detail ?? ''}`.trimEnd(), ...inside(1)]
  switch (node.type) {
    case 'doc': return inside(0)
    case 'paragraph': return runs(documentPieces(node.content)).map(run => at + run)
    case 'heading': return [`${at}h${node.attrs?.level}`, ...runs(documentPieces(node.content)).map(run => `${at}  ${run}`)]
    case 'codeBlock': return [at + code([node.attrs?.language, node.attrs?.meta].filter(Boolean).join(' '), node.content?.map(c => c.text).join('') ?? '')]
    case 'blockquote': return block('blockquote')
    case 'horizontalRule': return [`${at}hr`]
    case 'bulletList': return block('ul')
    case 'orderedList': return block('ol', node.attrs?.start === 1 ? '' : node.attrs?.start)
    case 'listItem': {
      if (node.attrs?.checked == null) return block('li')
      const [first, ...rest] = node.content ?? [] // the judge's reader sees a task as text that begins with [ ]
      return meaningOfDocument({ ...node, attrs: {}, content: [{ ...first, content: [{ type: 'text', text: node.attrs.checked ? '[x] ' : '[ ] ' }, ...(first?.content ?? [])] }, ...rest] }, depth)
    }
    case 'table': return block('table')
    case 'tableRow': return block('tr')
    case 'tableHeader': return block('th', node.attrs?.align)
    case 'tableCell': return block('td', node.attrs?.align)
    default: throw new Error(`unknown block ${node.type}`)
  }
}

function documentPieces(content: JSONContent[] = []): Piece[] {
  const names: Record<string, string> = { bold: 'strong', italic: 'em', strike: 's' }
  return content.map(node => {
    const looks = (node.marks ?? []).filter(m => m.type !== 'code').map(m => names[m.type] ?? link(m.attrs?.href, m.attrs?.title))
    switch (node.type) {
      case 'hardBreak': return { text: node.attrs?.soft ? '\n' : hard, looks }
      case 'image': return { text: image(node.attrs?.src, node.attrs?.alt ?? '', node.attrs?.title), looks, fixed: 'image' }
      case 'mention': return { text: '@', looks: [...looks, link(`user:${node.attrs?.user}`, null)] }
      default: return { text: node.text ?? '', looks, ...(node.marks?.some(m => m.type === 'code') && { fixed: 'code' }) }
    }
  })
}

function runs(all: Piece[]): string[] {
  const parts = all.flatMap(({ text, looks, fixed }) => (fixed ? [text] : text.split(/(⏎?\n|[ \t]+)/).filter(Boolean))
    .map(part => ({ text: part, looks: [...new Set(looks)].sort(), fixed, blank: !fixed && /^[ \t⏎\n]+$/.test(part) })))
  const result: { text: string; look: string; fixed: string | undefined }[] = []
  for (let i = 0; i < parts.length; i++) {
    const { fixed, blank } = parts[i]!
    let { text, looks } = parts[i]!
    if (blank) {
      const start = parts.slice(0, i).findLastIndex(p => !p.blank) + 1, end = parts.findIndex((p, k) => k > i && !p.blank)
      const breaks = parts.slice(start, end).filter(p => p.text.endsWith('\n'))
      if (start === 0 || end < 0) continue // not shown at the edges
      if (breaks.length && !text.endsWith('\n')) continue // nor beside a line break
      if (text === '\n' && breaks[0] !== parts[i]) text = hard
      // Nobody sees whether a space is bold or a line break is a link. Whether a space belongs to a link can be seen.
      looks = breaks.length ? [] : looks.filter(l => l.startsWith('a '))
    }
    const look = [...(fixed ? [fixed] : []), ...looks].join(' ')
    const last = result.at(-1)
    if (last?.look === look && fixed !== 'image') last.text += text
    else result.push({ text, look, fixed })
  }
  const first = result[0] // spaces after the box of a task
  if (first && !first.fixed) first.text = first.text.replace(/^(\[[ xX]\])[ \t⏎\n]+/, '$1 ')
  return result.map(r => JSON.stringify([r.text, r.look]))
}
