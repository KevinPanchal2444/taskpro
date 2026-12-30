import { Editor as Tiptap } from '@tiptap/core'
import { useId, useImperativeHandle, useLayoutEffect, useReducer, useRef, useState, type KeyboardEvent, type Ref } from 'react'
import { extensions } from './extensions'
import { Mentions, mentionAt, type Mention } from './Mentions'
import { toDocument } from './read'
import { Tools } from './Tools'
import { toMarkdown } from './write'
import type { Arrived, Person, Writer } from './Writer'
export { isTooMuch } from './read'

export type EditorProps = {
  ref: Ref<Writer>
  label: string
  start: string
  isFocused: boolean
  people: Person[]
  nameOf: (person: string) => string | undefined
  /** Where the small picture of a file is. */
  previewOf: (file: string) => string
  /** Whether something of this was taken: files that somebody pastes or drops. */
  onFiles: (transfer: DataTransfer | null) => boolean
  onChange: () => void
  onKeyDown: (e: Pick<KeyboardEvent, 'key' | 'ctrlKey' | 'metaKey' | 'preventDefault'>) => boolean
}

/** The editor itself. Only Writer.tsx uses it. */
export function Editor({ ref, label, start, isFocused, people, nameOf, previewOf, onFiles, onChange, onKeyDown }: EditorProps) {
  const id = useId()
  const place = useRef<HTMLDivElement>(null)
  const [editor, setEditor] = useState<Tiptap>()
  /** How the editor itself writes the text at the beginning, which can be other than how it was stored. */
  const untouched = useRef('')
  const [mention, setMention] = useState<Mention>()
  const [, drawAgain] = useReducer((n: number) => n + 1, 0)
  const list = useRef<{ press: (key: string) => boolean }>(null)

  // The editor is made once and asks for what is new by then.
  const latest = useRef({ nameOf, previewOf, onFiles, onChange, onKeyDown })
  useLayoutEffect(() => void (latest.current = { nameOf, previewOf, onFiles, onChange, onKeyDown }))
  const first = useRef({ label, start, isFocused })
  // Together with drawing it, and with the focus: until now somebody was typing in the plain field.
  useLayoutEffect(() => {
    const { label, start, isFocused } = first.current
    const made = new Tiptap({
      element: place.current,
      injectCSS: false, // they are in text.css
      extensions: extensions.map(e => {
        if (e.name === 'mention') return e.configure({ nameOf: (person: string) => latest.current.nameOf(person) })
        return e.name === 'image' ? e.configure({ addressOf: (file: string) => latest.current.previewOf(file) }) : e
      }),
      content: toDocument(start),
      editorProps: {
        attributes: { role: 'textbox', 'aria-multiline': 'true', 'aria-label': label, 'aria-autocomplete': 'list', 'data-text': '', class: 'min-h-[7rem] px-3 py-2' },
        handlePaste: (_, e) => latest.current.onFiles(e.clipboardData),
        handleDrop: (_, e, __, isMoved) => {
          const to = made.view.posAtCoords({ left: e.clientX, top: e.clientY })
          if (isMoved || !latest.current.onFiles(e.dataTransfer)) return false
          if (to) made.commands.setTextSelection(to.pos)
          return true
        },
        handleKeyDown: (_, e) => {
          if (!list.current?.press(e.key)) return latest.current.onKeyDown(e)
          e.preventDefault()
          return true
        },
      },
      onUpdate: () => latest.current.onChange(),
      onTransaction: ({ editor }) => {
        setMention(mentionAt(editor))
        drawAgain()
      },
    })
    untouched.current = toMarkdown(made.getJSON())
    setEditor(made)
    if (isFocused) {
      made.commands.setTextSelection(made.state.doc.content.size)
      made.view.focus() // at once, not as the command of the editor, which waits for a frame
    }
    return () => made.destroy()
  }, [])
  useImperativeHandle(ref, () => {
    const read = () => {
      const text = editor ? toMarkdown(editor.getJSON()) : untouched.current
      return text === untouched.current ? start : text // whoever changes nothing gets back what was there
    }
    // After what is selected, because a file arrives while somebody writes on.
    const insert = ({ id, name, isPicture }: Arrived) => {
      const address = `file:${id}`
      const what = isPicture ? { type: 'image', attrs: { src: address, alt: name } } : { type: 'text', text: name, marks: [{ type: 'link', attrs: { href: address } }] }
      editor?.commands.insertContentAt(editor.state.selection.to, [what, { type: 'text', text: ' ' }])
    }
    return { read, insert, focus: () => editor?.view.focus() } // at once as well
  }, [editor, start])

  return (
    <>
      {editor && <Tools editor={editor} />}
      <div ref={place} className="relative max-h-[50dvh] overflow-auto" />
      {editor && mention && <Mentions key={mention.from} ref={list} id={`${id}-people`} editor={editor} mention={mention} people={people} />}
    </>
  )
}
