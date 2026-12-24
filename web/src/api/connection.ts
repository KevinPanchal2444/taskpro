import { onlineManager } from '@tanstack/react-query'
import { useEffect, useSyncExternalStore } from 'react'

const look = () =>
  fetch('/.well-known/taskpro').then(
    answer => answer.status < 502 && onlineManager.setOnline(true),
    () => undefined, // Still gone, the next look is in five seconds.
  )

/** Says whether the server answers. While it does not, this asks again, so that the page comes back by itself. */
export function useConnected() {
  const connected = useSyncExternalStore(onlineManager.subscribe, () => onlineManager.isOnline())
  useEffect(() => {
    if (connected) return
    const timer = setInterval(look, 5_000)
    return () => clearInterval(timer)
  }, [connected])
  return connected
}
