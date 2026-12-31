import { useEffect, useRef } from 'react'
import { useIntl } from 'react-intl'
import type { Condition } from '../../api/gen/types'
import { announce } from '../../ui/messages'

/** The list says that it cannot count further. */
export const most = 1000

/** Tells a screen reader how many tasks there are after another filter. Others see it, and the focus stays in the filter. */
export function useSaidCount(conditions: Condition[] | undefined, count: number) {
  const { formatMessage } = useIntl()
  const filter = JSON.stringify(conditions)
  const last = useRef(filter)
  useEffect(() => {
    if (last.current === filter) return
    last.current = filter
    announce(formatMessage({ id: count > most ? 'list.count.more' : count ? 'list.count' : filter ? 'list.no_match' : 'list.empty' }, { count: Math.min(count, most) }))
  }, [filter, count, formatMessage])
}
