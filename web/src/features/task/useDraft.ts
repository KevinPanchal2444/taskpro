import { useSuspenseQuery } from '@tanstack/react-query'
import { useCallback, useEffect, useRef, useState } from 'react'
import { queries } from '../../api/queries'
import { dropDraft, keepDraft, readDraft, type Draft } from './drafts'

const pause = 400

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

  // Whoever closes the tab, or another task, within the pause loses nothing either.
  useEffect(() => {
    addEventListener('pagehide', keep)
    return () => {
      removeEventListener('pagehide', keep)
      keep()
    }
  }, [keep])

  return {
    saved: open ? undefined : saved,
    open,
    begin(draft: Omit<Draft, 'at' | 'key'> & { key?: string }) {
      const begun = { key: crypto.randomUUID(), ...draft }
      // Also after "Undo", when the place for the text may be closed already.
      if (begun.text !== begun.base.text) keepDraft(me, place, begun)
      setOpen(begun)
    },
    /** The same text, but from now on made from this one. */
    rebase(base: Draft['base']) {
      const next = { ...open!, base, text: read() }
      setOpen(next)
      keepDraft(me, place, next)
    },
    note() {
      clearTimeout(timer.current)
      timer.current = setTimeout(keep, pause)
    },
    /** Sent, or not wanted any more. */
    end() {
      clearTimeout(timer.current)
      timer.current = undefined
      dropDraft(me, place)
      setSaved(undefined)
      setOpen(undefined)
    },
  }
}
