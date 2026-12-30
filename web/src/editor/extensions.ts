import { InputRule, Node, wrappingInputRule, type Extensions } from '@tiptap/core'
import { Code } from '@tiptap/extension-code'
import { CodeBlock } from '@tiptap/extension-code-block'
import { HardBreak } from '@tiptap/extension-hard-break'
import { Image, type ImageOptions } from '@tiptap/extension-image'
import { Link } from '@tiptap/extension-link'
import { ListItem } from '@tiptap/extension-list'
import { Table, TableCell, TableHeader, TableRow } from '@tiptap/extension-table'
import { StarterKit } from '@tiptap/starter-kit'
import { fileIn } from '../api/files'
import { showPicture } from '../ui/Picture'

/** Links that may be clicked. Others keep their address in the text but are shown without a link. */
const isAllowedLink = (url: unknown) => typeof url === 'string' && /^(https?|mailto|user|file):/i.test(url)

/** An attribute of the document that the page does not show by itself. */
const kept = (value: unknown) => ({ default: value, rendered: false })

const Mention = Node.create({
  name: 'mention',
  group: 'inline',
  inline: true,
  atom: true,
  addOptions: (): { nameOf: (person: string) => string | undefined } => ({ nameOf: () => undefined }),
  addAttributes: () => ({ user: { default: null } }),
  parseHTML: () => [{ tag: 'span[data-user]', getAttrs: element => ({ user: element.getAttribute('data-user') }) }],
  renderHTML({ node }) {
    return ['span', { 'data-user': node.attrs.user, 'data-mention': '' }, `@${this.options.nameOf(node.attrs.user) ?? '?'}`]
  },
})

/** An item with a box to tick, if it is a task. */
const Item = ListItem.extend({
  content: 'block+',
  addAttributes: () => ({ checked: kept(null) }),
  addNodeView() {
    return ({ node, editor, getPos }) => {
      const dom = document.createElement('li')
      if (node.attrs.checked == null) return { dom, contentDOM: dom, update: next => next.type === node.type && next.attrs.checked == null }
      const box = document.createElement('input')
      const contentDOM = document.createElement('div')
      Object.assign(box, { type: 'checkbox', checked: node.attrs.checked, contentEditable: 'false', tabIndex: -1 })
      contentDOM.id = `item-${crypto.randomUUID()}`
      box.setAttribute('aria-labelledby', contentDOM.id)
      dom.dataset.task = ''
      dom.append(box, contentDOM)
      box.onchange = () => {
        const at = getPos()
        if (at !== undefined) editor.view.dispatch(editor.state.tr.setNodeAttribute(at, 'checked', box.checked))
      }
      return {
        dom,
        contentDOM,
        stopEvent: event => event.target === box,
        ignoreMutation: change => change.type !== 'selection' && !contentDOM.contains(change.target),
        update(next) {
          if (next.type !== node.type || next.attrs.checked == null) return false
          box.checked = next.attrs.checked
          return true
        },
      }
    }
  },
  /** "[ ] " at the beginning of an item, or of a paragraph, makes a task of it. */
  addInputRules() {
    const box = /^\s*\[([ x]?)\]\s$/
    const isTicked = (match: RegExpMatchArray) => match[1] === 'x'
    const inItem = new InputRule({
      find: box,
      handler: ({ state, range, match }) => {
        const { $from } = state.selection
        if ($from.node(-1)?.type !== this.type || $from.index(-1) > 0) return null
        state.tr.delete(range.from, range.to).setNodeAttribute($from.before(-1), 'checked', isTicked(match))
      },
    })
    const inParagraph = wrappingInputRule({ find: box, type: this.type, getAttributes: match => ({ checked: isTicked(match) }) })
    return [inItem, inParagraph]
  },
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
  Item,
  Image.extend<ImageOptions & { addressOf: (file: string) => string }>({
    addOptions() {
      return { ...this.parent!(), addressOf: () => '' }
    },
    addAttributes() {
      return { ...this.parent?.(), src: { default: null, parseHTML: element => (element.dataset.file ? `file:${element.dataset.file}` : element.getAttribute('src')) } }
    },
    // Pictures from other servers would tell those servers who reads the text. Only those of the task are shown.
    renderHTML({ node }) {
      const file = fileIn(node.attrs.src)
      return file ? ['img', { src: this.options.addressOf(file), 'data-file': file, alt: node.attrs.alt }] : ['span', node.attrs.alt || node.attrs.src || '']
    },
    addNodeView() {
      return ({ node }) => {
        const file = fileIn(node.attrs.src)
        if (!file) return { dom: Object.assign(document.createElement('span'), { textContent: node.attrs.alt || node.attrs.src || '' }) }
        const dom = Object.assign(document.createElement('img'), { alt: node.attrs.alt })
        return { dom, destroy: showPicture(dom, this.options.addressOf(file)) }
      }
    },
  }).configure({ inline: true }),
  Mention,
  Table,
  TableRow.extend({ content: '(tableCell | tableHeader)+' }),
  TableHeader.extend({ content: 'paragraph', addAttributes() { return { ...this.parent?.(), align: kept(null) } } }),
  TableCell.extend({ content: 'paragraph', addAttributes() { return { ...this.parent?.(), align: kept(null) } } }),
]
