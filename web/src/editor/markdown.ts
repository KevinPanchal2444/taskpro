// Turns stored Markdown into the editor's document and back without losing anything.
// Tiptap has a part for this, but it forgets escapes: "1\. not a list" came back as a list.
import type { JSONContent } from '@tiptap/core'
import type { AlignType, Definition, ListItem, Nodes, PhrasingContent, Root, RootContent, TableCell } from 'mdast'
import { fromMarkdown } from 'mdast-util-from-markdown'
import { gfmStrikethroughFromMarkdown, gfmStrikethroughToMarkdown } from 'mdast-util-gfm-strikethrough'
import { gfmTableFromMarkdown, gfmTableToMarkdown } from 'mdast-util-gfm-table'
import { gfmTaskListItemFromMarkdown, gfmTaskListItemToMarkdown } from 'mdast-util-gfm-task-list-item'
import { toMarkdown as write, type Handle, type Options } from 'mdast-util-to-markdown'
import { gfmStrikethrough } from 'micromark-extension-gfm-strikethrough'
import { gfmTable } from 'micromark-extension-gfm-table'
import { gfmTaskListItem } from 'micromark-extension-gfm-task-list-item'

type Mark = NonNullable<JSONContent['marks']>[number]

const reading = {
  extensions: [gfmTable(), gfmStrikethrough({ singleTilde: false }), gfmTaskListItem(), { disable: { null: ['htmlFlow', 'htmlText'] } }],
  mdastExtensions: [gfmTableFromMarkdown(), gfmStrikethroughFromMarkdown(), gfmTaskListItemFromMarkdown()],
}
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

/** The editor's document for a stored text. */
export function toDocument(markdown: string): JSONContent {
  const tree = fromMarkdown(markdown.replace(/\r\n?/g, '\n'), reading)
  const definitions = new Map<string, Definition>()
  const collect = (node: Nodes) => {
    if (node.type === 'definition' && !definitions.has(node.identifier)) definitions.set(node.identifier, node)
    if ('children' in node) node.children.forEach(collect)
  }
  collect(tree)

  const blocks = (nodes: RootContent[]) => {
    const all = nodes.flatMap(block)
    return all.length ? all : [{ type: 'paragraph' }]
  }
  const paragraph = (nodes: PhrasingContent[]): JSONContent => ({ type: 'paragraph', content: inline(nodes, []) })

  function block(node: RootContent): JSONContent[] {
    switch (node.type) {
      case 'paragraph': return [paragraph(node.children)]
      case 'heading': return [{ type: 'heading', attrs: { level: node.depth }, content: headingLines(node.depth, inline(node.children, [])) }]
      case 'blockquote': return [{ type: 'blockquote', content: blocks(node.children) }]
      case 'thematicBreak': return [{ type: 'horizontalRule' }]
      case 'code': return [{ type: 'codeBlock', attrs: { language: node.lang ?? null, meta: node.meta ?? null }, content: node.value ? [{ type: 'text', text: node.value }] : [] }]
      case 'list': return [{
        type: node.ordered ? 'orderedList' : 'bulletList',
        ...(node.ordered && { attrs: { start: node.start ?? 1 } }),
        content: node.children.map(item => ({ type: 'listItem', attrs: { checked: item.checked ?? null }, content: blocks(item.children) })),
      }]
      case 'table': {
        const columns = node.children[0]?.children.length ?? 0
        return [{
          type: 'table',
          content: node.children.map((row, r) => ({
            type: 'tableRow',
            content: Array.from({ length: columns }, (_, c) => ({
              type: r ? 'tableCell' : 'tableHeader',
              attrs: { align: node.align?.[c] ?? null },
              content: [paragraph(row.children[c]?.children ?? [])],
            })),
          })),
        }]
      }
      default: return [] // definitions: their addresses already stand in the links
    }
  }

  function inline(nodes: PhrasingContent[], marks: Mark[]): JSONContent[] {
    const leaf = (content: JSONContent): JSONContent => (marks.length ? { ...content, marks } : content)
    const inside = (children: PhrasingContent[], mark: Mark) => inline(children, marks.some(m => m.type === mark.type) ? marks : [...marks, mark])
    return nodes.flatMap(node => {
      switch (node.type) {
        case 'text': return node.value.split('\n').flatMap((text, i) => [
          ...(i ? [leaf({ type: 'hardBreak', attrs: { soft: true } })] : []), ...(text ? [leaf({ type: 'text', text })] : [])])
        case 'inlineCode': return [{ type: 'text', text: node.value.replaceAll('\n', ' '), marks: [...marks, { type: 'code' }] }]
        case 'break': return [leaf({ type: 'hardBreak', attrs: { soft: false } })]
        case 'strong': return inside(node.children, { type: 'bold' })
        case 'emphasis': return inside(node.children, { type: 'italic' })
        case 'delete': return inside(node.children, { type: 'strike' })
        case 'image': return [leaf({ type: 'image', attrs: { src: node.url, alt: node.alt ?? '', title: node.title ?? null } })]
        case 'imageReference': return [leaf({ type: 'image', attrs: { src: definitions.get(node.identifier)?.url, alt: node.alt ?? '', title: definitions.get(node.identifier)?.title ?? null } })]
        case 'link': case 'linkReference': {
          const { url, title } = node.type === 'link' ? node : definitions.get(node.identifier)!
          const only = node.children[0]
          if (url.startsWith('user:') && node.children.length === 1 && only?.type === 'text' && only.value === '@') return [leaf({ type: 'mention', attrs: { user: url.slice(5) } })]
          return inside(node.children, { type: 'link', attrs: { href: url, title: title ?? null } })
        }
        default: return []
      }
    })
  }

  return { type: 'doc', content: blocks(tree.children) }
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

/** Markdown has no line breaks in smaller headings, and with a "|" some readers would see a table. */
const headingLines = (level: number, content: JSONContent[] = []) =>
  level === 1 || (level === 2 && !JSON.stringify(content).includes('|')) ? content : oneLine(content)

const oneLine = (content: JSONContent[] = []) => content.map(c => (c.type === 'hardBreak' ? { type: 'text', text: ' ', marks: c.marks } : c))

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
