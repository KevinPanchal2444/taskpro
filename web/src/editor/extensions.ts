import { Node, type Extensions } from '@tiptap/core'
import { Code } from '@tiptap/extension-code'
import { CodeBlock } from '@tiptap/extension-code-block'
import { HardBreak } from '@tiptap/extension-hard-break'
import { Image } from '@tiptap/extension-image'
import { Link } from '@tiptap/extension-link'
import { ListItem } from '@tiptap/extension-list'
import { Table, TableCell, TableHeader, TableRow } from '@tiptap/extension-table'
import { StarterKit } from '@tiptap/starter-kit'

/** Links that may be clicked. Others keep their address in the text but are shown without a link. */
const isAllowedLink = (url: unknown) => typeof url === 'string' && /^(https?|mailto|user|file):/i.test(url)

/** An attribute of the document that the page does not show by itself. */
const kept = (value: unknown) => ({ default: value, rendered: false })

const Mention = Node.create({
  name: 'mention',
  group: 'inline',
  inline: true,
  atom: true,
  addAttributes: () => ({ user: { default: null } }),
  parseHTML: () => [{ tag: 'span[data-user]', getAttrs: element => ({ user: element.getAttribute('data-user') }) }],
  renderHTML: ({ node }) => ['span', { 'data-user': node.attrs.user }, '@'],
})

/** What a text may consist of: exactly what Markdown can hold, so that nothing is lost when it is saved. */
export const extensions: Extensions = [
  StarterKit.configure({ underline: false, link: false, code: false, codeBlock: false, hardBreak: false, listItem: false }),
  Link.extend({
    renderHTML({ mark, HTMLAttributes }) {
      return isAllowedLink(mark.attrs.href) ? (this.parent?.({ mark, HTMLAttributes }) ?? ['a', 0]) : ['span', 0]
    },
  }).configure({ openOnClick: false, isAllowedUri: isAllowedLink }),
  Code.extend({ excludes: '' }), // code can be bold or a link
  CodeBlock.extend({ addAttributes() { return { ...this.parent?.(), meta: kept(null) } } }),
  HardBreak.extend({ addAttributes: () => ({ soft: kept(false) }) }), // soft: a single new line in the stored text
  // Any item can be a task, also in a numbered list, and an item can begin with any block.
  ListItem.extend({ content: 'block+', addAttributes: () => ({ checked: kept(null) }) }),
  Image.extend({
    // Pictures from other servers would tell those servers who reads the text.
    renderHTML: ({ node }) => /^file:/i.test(node.attrs.src ?? '')
      ? ['img', { src: node.attrs.src, alt: node.attrs.alt, title: node.attrs.title }]
      : ['span', node.attrs.alt || node.attrs.src || ''],
  }).configure({ inline: true }),
  Mention,
  Table,
  TableRow.extend({ content: '(tableCell | tableHeader)+' }),
  TableHeader.extend({ content: 'paragraph', addAttributes() { return { ...this.parent?.(), align: kept(null) } } }),
  TableCell.extend({ content: 'paragraph', addAttributes() { return { ...this.parent?.(), align: kept(null) } } }),
]
