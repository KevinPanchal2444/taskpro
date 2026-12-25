import { useQueryClient } from '@tanstack/react-query'
import { useEffect } from 'react'

/** Keeps what is loaded of a workspace up to date while a page of it is open. The rules for that come after the page. */
export function useLive(workspace: string) {
  const client = useQueryClient()
  useEffect(() => {
    let stop: (() => void) | undefined
    let timer: ReturnType<typeof setTimeout>
    let isOpen = true
    const start = async () => {
      try {
        const { liveOf } = await import('./live')
        if (isOpen) stop = liveOf(client, workspace).start()
      } catch {
        if (isOpen) timer = setTimeout(() => void start(), 5_000) // The server is gone, and the page says so already.
      }
    }
    void start()
    return () => {
      isOpen = false
      clearTimeout(timer)
      stop?.()
    }
  }, [client, workspace])
}
