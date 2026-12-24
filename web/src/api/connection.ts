import { onlineManager } from '@tanstack/react-query'
import { useEffect, useSyncExternalStore } from 'react'
import { request } from './request'

/** `request` notes whether the server answered. "Busy" is an answer too; a proxy or the sign-in page of a network is none. */
const look = () => request('GET', '/.well-known/taskpro').catch(() => undefined) // Still gone, the next look is in five seconds.

// The browser knows only about its own network. The server may be on this computer, or gone although the network is back.
onlineManager.setEventListener(() => {
  addEventListener('online', look)
  addEventListener('offline', look)
  return () => {
    removeEventListener('online', look)
    removeEventListener('offline', look)
  }
})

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
