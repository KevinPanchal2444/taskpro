import { useCallback, useEffect, useImperativeHandle, useLayoutEffect, useRef, useState, type ComponentType, type KeyboardEvent, type Ref } from 'react'
import { flushSync } from 'react-dom'
import { FormattedMessage } from 'react-intl'
import { filesFrom, hasFiles } from '../ui/transfer'
import type { EditorProps } from './Editor'

/** A file that has arrived on the server and comes into the text. */
export type Arrived = { id: string; name: string; isPicture: boolean }
export type Writer = { read: () => string; focus: () => void; insert: (file: Arrived) => void }
export type Person = { id: string; name: string; picture?: string }
type Props = {
  ref: Ref<Writer>
  label: string
  /** The text at the beginning. A new one needs a new `key`. */
  start: string
  /** Whoever can be mentioned. */
  people: Person[]
  /** The name of somebody who is mentioned already and may be gone. */
  nameOf: (person: string) => string | undefined
  /** Where the small picture of a file is. */
  previewOf: (file: string) => string
  /** For files that somebody pastes or drops. Without it they are not taken. */
  onFiles?: (files: File[]) => void
  onChange: () => void
  /** On its way to the server. Nothing can be typed then, because it would be lost if the field closes. */
  isSent?: boolean
  /** Ctrl and Enter. */
  onSend: () => void
  /** Esc, which leaves the text, because the tab key also moves inside lists and tables. */
  onLeave: () => void
}

/**
 * The field for a text. The editor is large and comes only now, so at first there is a plain field: whoever types at once
 * loses nothing, and whoever gets no editor writes Markdown.
 */
export function Writer({ ref, start, isSent = false, onFiles, onSend, onLeave, ...rest }: Props) {
  const plain = useRef<HTMLTextAreaElement>(null)
  const editor = useRef<Writer>(null)
  const [now, setNow] = useState<{ Editor: ComponentType<EditorProps>; text: string; isFocused: boolean }>()
  const [isMissing, setMissing] = useState(false)
  useImperativeHandle(ref, () => ({
    read: () => editor.current?.read() ?? plain.current?.value ?? start,
    focus: () => (editor.current ?? plain.current)?.focus(),
    insert(file) {
      const field = plain.current
      if (editor.current || !field) return editor.current?.insert(file)
      const name = file.name.replace(/[\\[\]*_`<&~!]/g, '\\$&')
      field.setRangeText(`${file.isPicture ? '!' : ''}[${name}](file:${file.id}) `, field.selectionEnd, field.selectionEnd, 'end')
      rest.onChange()
    },
  }))
  useEffect(() => {
    const field = plain.current!
    field.focus()
    field.setSelectionRange(field.value.length, field.value.length)
    let isHere = true
    import('./Editor').then(
      // In one go, so that no key is pressed between the two fields.
      ({ Editor, isTooMuch }) => isHere && (isTooMuch(field.value) ? setMissing(true) : flushSync(() => setNow({ Editor, text: field.value, isFocused: document.activeElement === field }))),
      () => isHere && setMissing(true),
    )
    return () => void (isHere = false)
  }, [])
  // `inert` takes the focus away. If the text comes back, it goes there again, before the next key.
  const wasSent = useRef(false)
  useLayoutEffect(() => {
    if (wasSent.current && !isSent && document.activeElement === document.body) (editor.current ?? plain.current)?.focus()
    wasSent.current = isSent
  }, [isSent])
  const onKeyDown = useCallback(
    (e: Pick<KeyboardEvent, 'key' | 'ctrlKey' | 'metaKey' | 'preventDefault'>) => {
      const run = e.key === 'Escape' ? onLeave : e.key === 'Enter' && (e.ctrlKey || e.metaKey) ? onSend : undefined
      if (!run) return false
      e.preventDefault() // also for the task beside the page, which Esc would close
      run()
      return true
    },
    [onLeave, onSend],
  )
  const take = useCallback(
    (transfer: DataTransfer | null) => {
      const files = onFiles ? filesFrom(transfer) : []
      if (files.length) onFiles!(files)
      return files.length > 0
    },
    [onFiles],
  )
  return (
    <div data-writer="" inert={isSent} data-sending={isSent || undefined} className="overflow-clip rounded-card bg-sheet inset-ring inset-ring-line-strong focus-within:inset-ring-2 focus-within:inset-ring-focus forced-colors:border">
      {now ? (
        <now.Editor ref={editor} start={now.text} isFocused={now.isFocused} onKeyDown={onKeyDown} onFiles={take} {...rest} />
      ) : (
        <>
          <textarea
            ref={plain}
            aria-label={rest.label}
            defaultValue={start}
            onChange={rest.onChange}
            onKeyDown={onKeyDown}
            onPaste={e => take(e.clipboardData) && e.preventDefault()}
            onDragOver={e => onFiles && hasFiles(e.dataTransfer) && e.preventDefault()}
            onDrop={e => take(e.dataTransfer) && e.preventDefault()}
            className="block min-h-[8rem] w-full resize-none border-0 bg-transparent px-3 py-2 text-reading outline-0"
          />
          {isMissing && (
            <p className="px-3 pb-2 text-small text-muted">
              <FormattedMessage id="editor.missing" />
            </p>
          )}
        </>
      )}
    </div>
  )
}
