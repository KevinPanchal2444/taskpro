import type { JSONContent } from '@tiptap/core'
import type { AlignType, ListItem, PhrasingContent, Root, RootContent, TableCell } from 'mdast'
import { gfmStrikethroughToMarkdown } from 'mdast-util-gfm-strikethrough'
import { gfmTableToMarkdown } from 'mdast-util-gfm-table'
import { gfmTaskListItemToMarkdown } from 'mdast-util-gfm-task-list-item'
import { toMarkdown as write, type Handle, type Options } from 'mdast-util-to-markdown'
import { headingLines, oneLine, type Mark } from './read'

/** The library also writes strikethrough with one ~, which is not read as such. The empty function is never called. */
const strikethrough = Object.assign((() => '') as Handle, {
  attention: () => ({ construct: 'strikethrough', markers: ['~'], sizes: [2] }),
  peek: () => '~',
})

const writing: Options = {
  extensions: [gfmTableToMarkdown({ tablePipeAlign: false }), gfmStrikethroughToMarkdown(), gfmTaskListItemToMarkdown()],
  handlers: { delete: strikethrough },
  bullet: '-', rule: '_', // "- ---" would be a rule and no list
  emphasis: '*', fences: true, listItemIndent: 'one',
}

/** The text to store for the editor's document. */
export function toMarkdown(document: JSONContent): string {
  const tree: Root = { type: 'root', children: (document.content ?? []).flatMap(blockOut) }
  return write(tree, writing).replace(/\n+$/, '')
}

function blockOut(node: JSONContent): RootContent[] {
  const children = (node.content ?? []).flatMap(blockOut)
  switch (node.type) {
    case 'paragraph': {
      const content = inlineOut(node.content)
      return content.length ? [{ type: 'paragraph', children: content }] : [] // Markdown has no empty paragraphs
    }
    case 'heading': return [{ type: 'heading', depth: node.attrs?.level, children: inlineOut(headingLines(node.attrs?.level, node.content)) }]
    case 'blockquote': return [{ type: 'blockquote', children: children as [] }]
    case 'horizontalRule': return [{ type: 'thematicBreak' }]
    case 'codeBlock': return [{ type: 'code', lang: node.attrs?.language || null, meta: node.attrs?.meta || null, value: node.content?.map(c => c.text).join('') ?? '' }]
    case 'bulletList': case 'orderedList': return [{ type: 'list', ordered: node.type === 'orderedList', start: node.attrs?.start ?? 1, spread: false, children: children as unknown as ListItem[] }]
    case 'listItem': {
      // A task without a text is not a task for any reader, so it gets a space.
      if (node.attrs?.checked != null && children[0]?.type !== 'paragraph') children.unshift({ type: 'paragraph', children: [{ type: 'text', value: ' ' }] })
      // Without an empty line, a paragraph after a list would become a part of it, and an empty list a part of the paragraph.
      const simple = children.every((c, i) => i === 0 || (c.type === 'list' && c.children.every(item => item.children[0]?.type === 'paragraph')))
      return [{ type: 'listItem', checked: node.attrs?.checked ?? null, spread: !simple, children: children as [] }]
    }
    case 'table': {
      const align = (node.content?.[0]?.content ?? []).map(cell => (cell.attrs?.align ?? null) as AlignType)
      return [{ type: 'table', align, children: (node.content ?? []).map(row => ({ type: 'tableRow', children: (row.content ?? []).map(cellOut) })) }]
    }
    default: return []
  }
}

function cellOut(cell: JSONContent): TableCell {
  return { type: 'tableCell', children: inlineOut(oneLine(cell.content?.[0]?.content)) }
}

const isSpace = (node?: JSONContent) => node?.type === 'hardBreak' || (node?.type === 'text' && !hasMark(node, 'code') && /^[ \t]+$/.test(node.text ?? ''))
const hasMark = (node: JSONContent, type: string) => node.marks?.some(m => m.type === type) ?? false

function inlineOut(content: JSONContent[] = []): PhrasingContent[] {
  const pieces = content.flatMap(node => node.type !== 'text' || hasMark(node, 'code') ? [node] : (node.text ?? '').split(/([ \t]+)/).filter(Boolean).map(text => ({ ...node, text })))
  const result: JSONContent[] = []
  for (let i = 0; i < pieces.length;) {
    if (!isSpace(pieces[i])) { result.push(pieces[i++]!); continue }
    let end = i
    while (isSpace(pieces[end])) end++
    const before = result.at(-1), after = pieces[end], spaces = pieces.slice(i, end)
    i = end
    if (!before || !after) continue // spaces at the edges are not shown
    // Nobody sees whether a space is bold, and Markdown cannot write "**a **". So a space is what both its neighbours are.
    const both = before.marks?.filter(m => m.type !== 'code' && after.marks?.some(o => same(m, o))) ?? []
    const breaks = spaces.filter(s => s.type === 'hardBreak')
    ;(breaks.length ? breaks : spaces).forEach((space, n) => result.push({
      ...space,
      marks: [...both.filter(m => m.type !== 'link' || space.marks?.some(o => same(m, o))), ...(breaks.length ? [] : space.marks?.filter(m => m.type === 'link' && !both.some(o => same(m, o))) ?? [])],
      ...(n > 0 && breaks.length && { attrs: { soft: false } }), // two new lines in a row would begin a paragraph
    }))
  }
  return nest(result)
}

const same = (a: Mark, b: Mark) => a.type === b.type && a.attrs?.href === b.attrs?.href && a.attrs?.title === b.attrs?.title

/** Marks lie flat on each piece; Markdown nests them. The mark that reaches furthest goes outside. */
function nest(pieces: JSONContent[]): PhrasingContent[] {
  const result: PhrasingContent[] = []
  for (let i = 0; i < pieces.length;) {
    const piece = pieces[i]!
    const reach = (mark: Mark) => { let n = i; while (pieces[n]?.marks?.some(m => same(m, mark))) n++; return n }
    const outer = piece.marks?.filter(m => m.type !== 'code').sort((a, b) => reach(b) - reach(a) || a.type.localeCompare(b.type))[0]
    if (outer) {
      const end = reach(outer)
      const children = nest(pieces.slice(i, end).map(p => ({ ...p, marks: p.marks?.filter(m => !same(m, outer)) })))
      if (outer.type === 'link') result.push({ type: 'link', url: outer.attrs?.href ?? '', title: outer.attrs?.title ?? null, children: children as [] })
      else result.push({ type: ({ bold: 'strong', italic: 'emphasis', strike: 'delete' } as const)[outer.type as 'bold'], children })
      i = end
      continue
    }
    const last = result.at(-1)
    if (piece.type === 'hardBreak' && !piece.attrs?.soft) result.push({ type: 'break' })
    else if (piece.type === 'image') result.push({ type: 'image', url: piece.attrs?.src ?? '', alt: piece.attrs?.alt ?? '', title: piece.attrs?.title ?? null })
    else if (piece.type === 'mention') result.push({ type: 'link', url: `user:${piece.attrs?.user}`, children: [{ type: 'text', value: '@' }] })
    else {
      const code = hasMark(piece, 'code'), value = piece.type === 'hardBreak' ? '\n' : (piece.text ?? '')
      if (last?.type === (code ? 'inlineCode' : 'text')) last.value += value
      else result.push({ type: code ? 'inlineCode' : 'text', value })
    }
    i++
  }
  return result
}
