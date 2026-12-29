// Turns stored Markdown into the editor's document, and write.ts turns it back, without losing anything.
// Tiptap has a part for this, but it forgets escapes: "1\. not a list" came back as a list.
// Two files, because reading a text must not load what only writing needs.
import type { JSONContent } from '@tiptap/core'
import type { Definition, Nodes, PhrasingContent, RootContent } from 'mdast'
import { fromMarkdown } from 'mdast-util-from-markdown'
import { gfmStrikethroughFromMarkdown } from 'mdast-util-gfm-strikethrough'
import { gfmTableFromMarkdown } from 'mdast-util-gfm-table'
import { gfmTaskListItemFromMarkdown } from 'mdast-util-gfm-task-list-item'
import { gfmStrikethrough } from 'micromark-extension-gfm-strikethrough'
import { gfmTable } from 'micromark-extension-gfm-table'
import { gfmTaskListItem } from 'micromark-extension-gfm-task-list-item'

export type Mark = NonNullable<JSONContent['marks']>[number]

const reading = {
  extensions: [gfmTable(), gfmStrikethrough({ singleTilde: false }), gfmTaskListItem(), { disable: { null: ['htmlFlow', 'htmlText'] } }],
  mdastExtensions: [gfmTableFromMarkdown(), gfmStrikethroughFromMarkdown(), gfmTaskListItemFromMarkdown()],
}

/**
 * Whether reading a text would take seconds or fail, because somebody has nested hundreds of quotes and lists, or because
 * thousands of stars without a pair stand in one paragraph. Such a text is shown as it was typed.
 */
export function isTooMuch(markdown: string) {
  let nested = 0
  for (const line of markdown.split(/\r\n?|\n/)) {
    const begin = /^(?:[ \t]*(?:>|[-+*](?=[ \t])|\d{1,9}[.)](?=[ \t])))+/.exec(line)?.[0]
    const levels = begin?.match(/>|[-+*]|\d+/g)?.length ?? 0
    if (levels > mostLevels || (nested += levels ** 2) > mostNested) return true
  }
  let signs = 0
  // Only what surely begins something new separates, because the time grows with the square of the signs that stand together.
  for (const part of markdown.split(/(?:\r\n?|\n)(?=[ \t]*(?:\r|\n)| {0,3}(?:[-+*]|1[.)])[ \t]+\S| {0,3}#{1,6}[ \t])/)) if ((signs += (part.match(/[*_~]+/g)?.length ?? 0) ** 2) > mostSigns) return true
  return false
}
const mostLevels = 50
const mostNested = 200_000
const mostSigns = 4_000_000

/** The editor's document for a stored text. */
export function toDocument(markdown: string): JSONContent {
  const text = markdown.replace(/\r\n?/g, '\n')
  const tree = fromMarkdown(text, reading)
  const definitions = new Map<string, Definition>()
  const used = new Set<string>()
  const collect = (node: Nodes) => {
    if (node.type === 'definition' && !definitions.has(node.identifier)) definitions.set(node.identifier, node)
    if (node.type === 'linkReference' || node.type === 'imageReference') used.add(node.identifier)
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
      // The address already stands in the links. But "[Mon]: closed" was never meant as one.
      case 'definition': return used.has(node.identifier) || !/^[\w-]+$/.test(node.url) ? [] : [paragraph([{ type: 'text', value: text.slice(node.position!.start.offset, node.position!.end.offset) }])]
      default: return []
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

/** Markdown has no line breaks in smaller headings, and with a "|" some readers would see a table. */
export const headingLines = (level: number, content: JSONContent[] = []) =>
  level === 1 || (level === 2 && !JSON.stringify(content).includes('|')) ? content : oneLine(content)

export const oneLine = (content: JSONContent[] = []) => content.map(c => (c.type === 'hardBreak' ? { type: 'text', text: ' ', marks: c.marks } : c))
