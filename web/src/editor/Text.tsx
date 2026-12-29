import { useEffect, useState } from 'react'
import type { Around, Reader } from './Reader'

let reader: typeof Reader | undefined
const load = async () => (reader = (await import('./Reader')).Reader)

/** A stored text for reading. Until the script that knows Markdown has come, it stands there as it was typed. */
export function Text(props: Around & { text: string }) {
  const [Loaded, setLoaded] = useState(() => reader)
  useEffect(() => {
    if (Loaded) return
    let isHere = true
    load().then(
      come => isHere && setLoaded(() => come),
      () => {}, // it can be read as it was typed, too, and the next text asks again
    )
    return () => void (isHere = false)
  }, [Loaded])
  return Loaded ? (
    <Loaded {...props} />
  ) : (
    <div data-text className="whitespace-pre-wrap">
      {props.text}
    </div>
  )
}
