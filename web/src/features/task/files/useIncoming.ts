import { useEffect, useRef, useState, type DragEvent as Dragged } from 'react'
import { filesFrom, hasFiles } from '../../../ui/transfer'

/**
 * For what is dropped anywhere on the task, or pasted while no text is being written. A text takes its own. Without
 * `onFiles` nothing is taken.
 */
export function useIncoming(onFiles?: (files: File[]) => void) {
  const [isOver, setOver] = useState(false)
  const latest = useRef(onFiles)
  useEffect(() => void (latest.current = onFiles))
  useEffect(() => {
    // Beside the task the browser would open the file, and the page would be gone.
    const refuse = (e: DragEvent) => {
      if (e.defaultPrevented || !hasFiles(e.dataTransfer)) return
      e.preventDefault()
      e.dataTransfer!.dropEffect = 'none'
    }
    const paste = (e: ClipboardEvent) => {
      if (e.defaultPrevented || !latest.current || (e.target as Element).closest?.('input, textarea, [contenteditable=true], [role=dialog]')) return
      const files = filesFrom(e.clipboardData)
      if (files.length) latest.current(files)
    }
    addEventListener('dragover', refuse)
    addEventListener('drop', refuse)
    addEventListener('paste', paste)
    return () => {
      removeEventListener('dragover', refuse)
      removeEventListener('drop', refuse)
      removeEventListener('paste', paste)
    }
  }, [])
  const places = {
    onDragOver(e: Dragged) {
      if (!onFiles || !hasFiles(e.dataTransfer)) return
      const isText = !!(e.target as Element).closest('[data-writer]')
      setOver(!isText)
      if (isText) return
      e.preventDefault()
      e.dataTransfer.dropEffect = 'copy'
    },
    onDragLeave: (e: Dragged) => void (e.currentTarget.contains(e.relatedTarget as Node | null) || setOver(false)),
    onDrop(e: Dragged) {
      setOver(false)
      if (!onFiles || e.defaultPrevented || !hasFiles(e.dataTransfer)) return
      e.preventDefault()
      const files = filesFrom(e.dataTransfer)
      if (files.length) onFiles(files)
    },
  }
  return { isOver, places }
}
