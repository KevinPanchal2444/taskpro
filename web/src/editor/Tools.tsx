import type { Editor } from '@tiptap/core'
import { Toolbar } from 'radix-ui'
import { useState, type ReactNode } from 'react'
import { FormattedMessage, useIntl } from 'react-intl'
import { fieldOf, Form, useFields } from '../api/Form'
import { Dialog } from '../ui/Dialog'
import { TextField } from '../ui/fields'
import { Icon } from '../ui/Icon'
import { ChoiceMenu, Menu, MenuAction, type Choice } from '../ui/Menu'

const toolClass =
  'inline-flex min-h-[2rem] items-center gap-1 rounded-control px-2 text-muted [transition:background_var(--time-quick)] hover:bg-hover hover:text-ink aria-pressed:bg-ink/8 aria-pressed:text-ink data-[state=open]:bg-ink/8 max-medium:min-h-[2.75rem] max-medium:px-3'

const kinds = ['paragraph', 'heading1', 'heading2', 'heading3', 'blockquote', 'codeBlock', 'bulletList', 'orderedList', 'tasks'] as const
type Kind = (typeof kinds)[number]

/** What the paragraph with the cursor is. */
function kindOf(editor: Editor): Kind {
  for (const level of [1, 2, 3]) if (editor.isActive('heading', { level })) return `heading${level}` as Kind
  if (editor.isActive('codeBlock')) return 'codeBlock'
  if (editor.isActive('listItem')) return editor.getAttributes('listItem').checked != null ? 'tasks' : editor.isActive('orderedList') ? 'orderedList' : 'bulletList'
  return editor.isActive('blockquote') ? 'blockquote' : 'paragraph'
}

function make(editor: Editor, now: Kind, wanted: Kind) {
  const chain = editor.chain().focus()
  // First an ordinary paragraph again, and from there to what is wanted.
  if (now === 'bulletList' || now === 'orderedList' || now === 'tasks') {
    if (wanted === 'tasks') return chain.updateAttributes('listItem', { checked: false }).run()
    if (wanted === 'bulletList' || wanted === 'orderedList') {
      chain.updateAttributes('listItem', { checked: null })
      if (editor.isActive(wanted)) return chain.run() // a checklist can have points or numbers
    } else chain.liftListItem('listItem')
  }
  if (now === 'blockquote') chain.lift('blockquote')
  if (now === 'codeBlock' || now.startsWith('heading')) chain.setParagraph()
  if (wanted.startsWith('heading')) chain.setHeading({ level: Number(wanted.at(-1)) as 1 })
  if (wanted === 'blockquote') chain.setBlockquote()
  if (wanted === 'codeBlock') chain.setCodeBlock()
  if (wanted === 'bulletList') chain.toggleBulletList()
  if (wanted === 'orderedList') chain.toggleOrderedList()
  if (wanted === 'tasks') chain.toggleBulletList().updateAttributes('listItem', { checked: false })
  return chain.run()
}

/** Above the text: what one could also type as Markdown. */
export function Tools({ editor }: { editor: Editor }) {
  const { formatMessage } = useIntl()
  const [isLinking, setLinking] = useState(false)
  const name = (id: string) => formatMessage({ id: `editor.${id}` as 'editor.bold' })
  // A menu that closes calls this a moment later, and by then the field can be gone.
  const back = () => void (editor.isDestroyed || editor.commands.focus())
  const mark = (type: 'bold' | 'italic' | 'strike' | 'code', letters: ReactNode) => (
    <Toolbar.Button
      className={toolClass}
      aria-label={name(type)}
      title={name(type)}
      aria-pressed={editor.isActive(type)}
      // The text keeps the focus and what is selected there.
      onPointerDown={e => e.preventDefault()}
      onClick={() => editor.chain().focus().toggleMark(type).run()}
    >
      {letters}
    </Toolbar.Button>
  )
  const now = kindOf(editor)
  const choices: Choice<Kind>[] = kinds.map(kind => ({ value: kind, text: name(`kind.${kind}`) }))
  const isInTable = editor.isActive('table')
  const table = (run: (chain: ReturnType<Editor['chain']>) => ReturnType<Editor['chain']>) => () => void run(editor.chain().focus()).run()
  return (
    <Toolbar.Root className="flex flex-wrap items-center gap-[2px] border-be border-line p-1" aria-label={name('tools')}>
      <ChoiceMenu
        name={name('kind')}
        chosen={now}
        choices={choices}
        onPick={wanted => wanted !== now && make(editor, now, wanted)}
        onClosed={back}
        trigger={
          <Toolbar.Button className={toolClass}>
            <span className="sr-only">{name('kind')}: </span>
            {name(`kind.${now}`)}
            <Icon name="caret-down" className="text-[0.75rem]" />
          </Toolbar.Button>
        }
      />
      {mark('bold', <strong>{name('bold.letter')}</strong>)}
      {mark('italic', <em>{name('italic.letter')}</em>)}
      {mark('strike', <s>{name('strike.letter')}</s>)}
      {mark('code', <span aria-hidden="true">{'</>'}</span>)}
      <Toolbar.Button className={toolClass} aria-pressed={editor.isActive('link')} onClick={() => setLinking(true)}>
        {name('link')}
      </Toolbar.Button>
      <Menu
        name={name('table')}
        onClosed={back}
        trigger={
          <Toolbar.Button className={toolClass} aria-pressed={isInTable}>
            {name('table')}
            <Icon name="caret-down" className="text-[0.75rem]" />
          </Toolbar.Button>
        }
      >
        {isInTable ? (
          <>
            <MenuAction onPick={table(c => c.addRowAfter())}>{name('table.row')}</MenuAction>
            <MenuAction onPick={table(c => c.addColumnAfter())}>{name('table.column')}</MenuAction>
            <MenuAction onPick={table(c => c.deleteRow())}>{name('table.row.delete')}</MenuAction>
            <MenuAction onPick={table(c => c.deleteColumn())}>{name('table.column.delete')}</MenuAction>
            <MenuAction onPick={table(c => c.deleteTable())}>{name('table.delete')}</MenuAction>
          </>
        ) : (
          <MenuAction onPick={table(c => c.insertTable({ rows: 3, cols: 3, withHeaderRow: true }))}>{name('table.new')}</MenuAction>
        )}
      </Menu>
      <Dialog title={<FormattedMessage id="editor.link" />} open={isLinking} onClose={() => setLinking(false)}>
        <LinkFields editor={editor} onClose={() => setLinking(false)} />
      </Dialog>
    </Toolbar.Root>
  )
}

/** Without a scheme it is an address of the web. */
const completed = (address: string) => (/^[a-z][a-z0-9+.-]*:/i.test(address) ? address : /^[^\s/@]+@[^\s/@]+$/.test(address) ? `mailto:${address}` : `https://${address}`)

function LinkFields({ editor, onClose }: { editor: Editor; onClose: () => void }) {
  const { formatMessage } = useIntl()
  const old = (editor.getAttributes('link').href as string | undefined) ?? ''
  const form = useFields({ address: old })
  const send = ({ address }: { address: string }) => {
    const href = address.trim() && completed(address.trim())
    onClose()
    const chain = editor.chain().focus().extendMarkRange('link')
    if (!href) chain.unsetMark('link').run()
    else if (editor.state.selection.empty && !old) chain.insertContent({ type: 'text', text: address.trim(), marks: [{ type: 'link', attrs: { href } }] }).run()
    else chain.setMark('link', { href }).run()
    return Promise.resolve()
  }
  const check = (address: string) => (!address.trim() || /^(https?|mailto):./i.test(completed(address.trim())) ? undefined : formatMessage({ id: 'editor.link.wrong' }))
  return (
    <Form form={form} onSend={send} onCancel={onClose} action={<FormattedMessage id="editor.link.set" />}>
      <TextField label={formatMessage({ id: 'editor.link.address' })} help={old && formatMessage({ id: 'editor.link.help' })} autoComplete="off" {...fieldOf(form, 'address', check)} />
    </Form>
  )
}
