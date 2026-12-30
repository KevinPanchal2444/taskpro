import { useQueryClient } from '@tanstack/react-query'
import { useEffect, useState } from 'react'
import { liveOf } from '../../api/live/live'
import type { Asked } from '../../api/live/lists'

/** Loads the next hundred of a list while `isWanted`. */
export function useMore(workspace: string, asked: Asked, isWanted: boolean) {
  const client = useQueryClient()
  const [state, setState] = useState<'' | 'loading' | 'failed'>('')
  useEffect(() => {
    if (!isWanted || state) return
    // eslint-disable-next-line react-hooks/set-state-in-effect -- it says that the question is on its way
    setState('loading')
    liveOf(client, workspace)
      .more(asked)
      .then(
        () => setState(''),
        () => setState('failed'),
      )
  }, [isWanted, state, client, workspace, asked])
  return { isFailed: state === 'failed', again: () => setState('') }
}
