import { useRef } from 'react'

/**
 * For whatever creates something: a key for each content. If no answer comes and somebody sends the same again, it goes with
 * the same key, and the server makes it only once.
 */
export function useKeys() {
  const unanswered = useRef(new Map<string, string>())
  return async function withKey<Answer>(content: object, send: (idempotencyKey: string) => Promise<Answer>) {
    const name = JSON.stringify(content)
    const key = unanswered.current.get(name) ?? crypto.randomUUID()
    unanswered.current.delete(name) // the same title twice on purpose makes two
    try {
      return await send(key)
    } catch (e) {
      unanswered.current.set(name, key)
      throw e
    }
  }
}
