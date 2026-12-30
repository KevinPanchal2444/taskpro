import { useSuspenseQuery } from '@tanstack/react-query'
import { useCallback, useEffect, useLayoutEffect, useRef, useState } from 'react'
import { queries } from '../../api/queries'
import { dropDraft, keepDraft, readDraft, type Draft } from './drafts'

const pause = 400

type Begin = Omit<Draft, 'at' | 'key'> & { key?: string }
/** The place that is on the page now. "Undo" can come from one that was there before, whose field is gone. */
const onPage = new Map<string, (draft: Begin) => void>()

/**
 * A text that is being written at one place, such as the description of a task. `begin` opens the field, with `saved` if
 * somebody goes on with what they began earlier. `note` is called with every change and keeps the text after a short pause.
 */
export function useDraft(place: string, read: () => string) {
  const { id: me } = useSuspenseQuery(queries.me).data
  const [saved, setSaved] = useState(() => readDraft(me, place))
  const [open, setOpen] = useState<Omit<Draft, 'at'>>()
  const timer = useRef<ReturnType<typeof setTimeout>>(undefined)
  const latest = useRef({ open, read })
  const isHere = useRef(false)
  useEffect(() => void (latest.current = { open, read }))

  const keep = useCallback(() => {
    clearTimeout(timer.current)
    const { open, read } = latest.current
    if (!timer.current || !open) return
    timer.current = undefined
    const text = read()
    if (text === open.base.text) dropDraft(me, place)
    else keepDraft(me, place, { ...open, text })
  }, [me, place])

  // Whoever closes the tab, or another task, within the pause loses nothing either. Before the field is taken away, which
  // holds the text: an ordinary effect ends only after that.
  useLayoutEffect(() => {
    addEventListener('pagehide', keep)
    addEventListener('beforeunload', keep) // Firefox stops the code of a closing tab in the middle, unless the page listens to this
    isHere.current = true
    return () => {
      removeEventListener('pagehide', keep)
      removeEventListener('beforeunload', keep)
      keep()
      isHere.current = false
    }
  }, [keep])

  const begin = (draft: Begin) => {
    const { open: last, read } = latest.current
    const open = isHere.current ? last : undefined
    const other = readDraft(me, place)
    // "Undo" of a text that was discarded, while somebody writes the next one, or has kept it. Neither is lost.
    const now = open ? read() : other && other.key !== draft.key ? other.text : ''
    const text = now.trim() && now !== (open ?? other)!.base.text && now !== draft.text ? `${draft.text}\n\n${now}` : draft.text
    const begun = { key: crypto.randomUUID(), ...draft, text }
    // Also after "Undo", when the place for the text may be closed already.
    if (begun.text !== begun.base.text) keepDraft(me, place, begun)
    setOpen(begun)
  }
  useLayoutEffect(() => {
    onPage.set(place, begin)
    return () => void (onPage.get(place) === begin && onPage.delete(place))
  })
  /** After the field is gone, only the draft of this very text may be touched. Perhaps somebody has come back and written on. */
  const isMine = (text?: string) => isHere.current || readDraft(me, place)?.text === text

  return {
    saved: open ? undefined : saved,
    open,
    begin: (draft: Begin) => (onPage.get(place) ?? begin)(draft),
    /** The same text, but from now on made from this one. */
    rebase(base: Draft['base']) {
      const next = { ...open!, base, text: read() }
      setOpen(next)
      keepDraft(me, place, next)
    },
    /** The text that was just sent, but as another one than what was sent before. */
    renew(text: string) {
      const next = { ...open!, key: crypto.randomUUID(), text }
      setOpen(next)
      if (isMine(text)) keepDraft(me, place, next)
    },
    note() {
      clearTimeout(timer.current)
      timer.current = setTimeout(keep, pause)
    },
    /** Sent, namely this text, or not wanted any more. */
    end(sent?: string) {
      if (!isMine(sent)) return
      clearTimeout(timer.current)
      timer.current = undefined
      dropDraft(me, place)
      setSaved(undefined)
      setOpen(undefined)
    },
  }
}
